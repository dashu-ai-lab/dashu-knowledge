package contextapp

import (
	"context"
	"sync"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// fakeStore 以构造函数注入的内存结构替代真实事务仓储，不使用运行时打桩。
// mu 只用于并发用例的计数与映射安全，不模拟真实事务隔离级别。
type fakeStore struct {
	mu         sync.Mutex
	operations map[string]Operation
	glossary   map[string]contextdomain.GlossaryEntry
	memory     map[string]contextdomain.MemoryEntry
	events     map[string]bool
	glossReads int
	memReads   int
	writes     int
}

// fakeAuthority 记录在线验权、批准消费与源修订核验的调用次数与逐类动作。
type fakeAuthority struct {
	mu                                  sync.Mutex
	verifyErr, approvalErr, revisionErr error
	kindErr                             map[string]error
	ops                                 []string
	verifies, approvals, revisions      int
}

type fakeUnit struct{ store *fakeStore }

func testScope() Scope {
	return Scope{Environment: "env-test", Tenant: "tenant-test", Actor: "actor-test"}
}

func newFakes() (*Service, *fakeStore, *fakeAuthority) {
	st := &fakeStore{operations: map[string]Operation{}, glossary: map[string]contextdomain.GlossaryEntry{},
		memory: map[string]contextdomain.MemoryEntry{}, events: map[string]bool{}}
	au := &fakeAuthority{}
	svc, err := New(st, au)
	if err != nil {
		panic(err)
	}
	return svc, st, au
}

func keyOf(op, key string) string { return op + ":" + key }

// Within 不持锁，事务内各写方法各自加锁，避免与嵌套读形成自锁。
func (f *fakeStore) Within(_ context.Context, fn func(Unit) error) error {
	return fn(&fakeUnit{store: f})
}

func (f *fakeStore) OperationByKey(_ context.Context, _ Scope, op, key string) (Operation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	got, ok := f.operations[keyOf(op, key)]
	if !ok {
		return Operation{}, ErrNoOperation
	}
	return got, nil
}

func (f *fakeStore) CurrentGlossary(_ context.Context, _ Scope,
	id string) (contextdomain.GlossaryEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.glossReads++
	got, ok := f.glossary[id]
	if !ok {
		return contextdomain.GlossaryEntry{}, ErrNoOperation
	}
	return got, nil
}

func (f *fakeStore) ListGlossary(_ context.Context, _ Scope,
	_ PageQuery) ([]contextdomain.GlossaryEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.glossReads++
	out := []contextdomain.GlossaryEntry{}
	for _, item := range f.glossary {
		if item.State == contextdomain.StateActive {
			out = append(out, item)
		}
	}
	return out, nil
}

func (f *fakeStore) CurrentMemory(_ context.Context, _ Scope,
	id string) (contextdomain.MemoryEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.memReads++
	got, ok := f.memory[id]
	if !ok {
		return contextdomain.MemoryEntry{}, ErrNoOperation
	}
	return got, nil
}

func (f *fakeStore) ListMemory(_ context.Context, _ Scope,
	_ PageQuery) ([]contextdomain.MemoryEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.memReads++
	out := []contextdomain.MemoryEntry{}
	for _, item := range f.memory {
		if item.State == contextdomain.StateActive {
			out = append(out, item)
		}
	}
	return out, nil
}

func (u *fakeUnit) PutGlossaryVersion(_ context.Context, _ Scope, row GlossaryVersion) error {
	f := u.store
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, item := range f.glossary {
		if item.EntryID == row.EntryID && item.State == contextdomain.StateActive {
			item.State = contextdomain.StateInvalidated
			f.glossary[id] = item
		}
	}
	if row.State == contextdomain.StateActive {
		for _, item := range f.glossary {
			if item.State == contextdomain.StateActive &&
				string(item.ScopeKind) == row.ScopeKind && item.ScopeRef == row.ScopeRef &&
				item.Language == row.Language &&
				contextdomain.NormalizeTerm(item.Term) == row.NormalizedTerm {
				return specconst.ConflictState
			}
		}
	}
	f.writes++
	f.glossary[row.EntryID] = contextdomain.GlossaryEntry{
		EntryID: row.EntryID, VersionID: row.VersionID, Digest: row.Digest,
		ScopeKind: contextdomain.ScopeKind(row.ScopeKind), ScopeRef: row.ScopeRef,
		Language: row.Language, Term: row.Term, Definition: row.Definition,
		Synonyms: row.Synonyms, SourceRef: contextdomain.Ref{ID: row.SourceRef,
			VersionID: row.VersionID, Digest: row.Digest}, State: row.State,
	}
	return nil
}

func (u *fakeUnit) PutMemoryVersion(_ context.Context, _ Scope, row MemoryVersion) error {
	f := u.store
	f.mu.Lock()
	defer f.mu.Unlock()
	if row.SourceEventID != "" {
		if f.events[row.SourceEventID] {
			return specconst.ConflictState
		}
		f.events[row.SourceEventID] = true
	}
	for id, item := range f.memory {
		if item.EntryID == row.EntryID && item.State == contextdomain.StateActive {
			item.State = contextdomain.StateInvalidated
			f.memory[id] = item
		}
	}
	f.writes++
	f.memory[row.EntryID] = contextdomain.MemoryEntry{
		EntryID: row.EntryID, VersionID: row.VersionID, Digest: row.Digest,
		ScopeKind: contextdomain.ScopeKind(row.ScopeKind), ScopeRef: row.ScopeRef,
		SourceRef:  contextdomain.Ref{ID: row.SourceRef, VersionID: row.VersionID, Digest: row.Digest},
		ContentRef: contextdomain.Ref{ID: row.ContentRef, VersionID: row.VersionID, Digest: row.Digest},
		Content:    row.Content, Confidence: row.Confidence, ExpiresAt: row.ExpiresAt, State: row.State,
	}
	return nil
}

func (u *fakeUnit) PutOperation(_ context.Context, _ Scope, op Operation) error {
	f := u.store
	f.mu.Lock()
	defer f.mu.Unlock()
	f.operations[keyOf(op.Kind, op.IdempotencyKey)] = op
	return nil
}

func (u *fakeUnit) ConfirmOperation(_ context.Context, _ Scope, id string,
	receipt []byte, audit string) error {
	f := u.store
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, op := range f.operations {
		if op.OperationID == id {
			op.State, op.Receipt, op.AuditIntent = stateConfirmed, receipt, audit
			f.operations[k] = op
			return nil
		}
	}
	return specconst.NotFound
}

func (a *fakeAuthority) Verify(_ context.Context, _ Scope, op string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.verifies++
	a.ops = append(a.ops, op)
	if err, ok := a.kindErr[op]; ok {
		return err
	}
	return a.verifyErr
}

func (a *fakeAuthority) ConsumeApproval(_ context.Context, _ Scope, _, _ string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.approvals++
	return a.approvalErr
}

func (a *fakeAuthority) VerifySourceRevision(_ context.Context, _ Scope, _, _ string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.revisions++
	return a.revisionErr
}
