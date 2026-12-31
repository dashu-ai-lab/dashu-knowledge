package integration

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 本文件仅提供「模拟」级证据：内存事务快照不冒充隔离 PostgreSQL 空库同条件复测。
const (
	txDigest     = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	txConcurrent = 8
	txEnv        = "env-tx"
	txTenant     = "tenant-tx"
	txScopeRef   = "alice"
	txTerm       = "部署"
)

var txScope = contextapp.Scope{Environment: txEnv, Tenant: txTenant, Actor: txScopeRef}

// txRef 给出仓储投影所需的合法三字段精确引用。
func txRef() contextdomain.Ref {
	return contextdomain.Ref{ID: "src-01", VersionID: "ver-01", Digest: txDigest}
}

// transactionRow 是一条版本快照，按作用域组合键与当前标记区分历史行。
type transactionRow struct {
	env, tenant, entry, version, state string
	current                            bool
}

// transactionStore 以事务快照模拟三表仓储边界，不复制 SQL 裁决为业务规则。
type transactionStore struct {
	mu      sync.Mutex
	rows    []transactionRow
	ops     map[string]contextapp.Operation
	failPut bool
}

// Within 在持锁期间执行回调并保留快照；失败整笔回滚版本与命令。
func (s *transactionStore) Within(_ context.Context, fn func(contextapp.Unit) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := append([]transactionRow(nil), s.rows...)
	ops := map[string]contextapp.Operation{}
	for k, v := range s.ops {
		ops[k] = v
	}
	if err := fn(&transactionUnit{store: s}); err != nil {
		s.rows, s.ops = rows, ops
		return err
	}
	return nil
}

func (s *transactionStore) OperationByKey(_ context.Context, _ contextapp.Scope, op,
	key string) (contextapp.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	got, ok := s.ops[op+":"+key]
	if !ok {
		return contextapp.Operation{}, contextapp.ErrNoOperation
	}
	return got, nil
}

func (s *transactionStore) CurrentGlossary(_ context.Context, _ contextapp.Scope,
	id string) (contextdomain.GlossaryEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.rows {
		if row.entry == id && row.current && row.state == contextdomain.StateActive {
			return contextdomain.GlossaryEntry{EntryID: id, VersionID: row.version,
				Digest: txDigest, ScopeKind: contextdomain.ScopePersonal, ScopeRef: txScopeRef,
				Language: "zh-CN", Term: txTerm, Definition: "部署说明", Synonyms: []string{},
				SourceRef: txRef(), State: row.state}, nil
		}
	}
	return contextdomain.GlossaryEntry{}, contextapp.ErrNoOperation
}

func (s *transactionStore) ListGlossary(context.Context, contextapp.Scope,
	contextapp.PageQuery) ([]contextdomain.GlossaryEntry, error) {
	return []contextdomain.GlossaryEntry{}, nil
}

func (s *transactionStore) CurrentMemory(context.Context, contextapp.Scope,
	string) (contextdomain.MemoryEntry, error) {
	return contextdomain.MemoryEntry{}, contextapp.ErrNoOperation
}

func (s *transactionStore) ListMemory(context.Context, contextapp.Scope,
	contextapp.PageQuery) ([]contextdomain.MemoryEntry, error) {
	return []contextdomain.MemoryEntry{}, nil
}

type transactionUnit struct{ store *transactionStore }

// putVersion 同事务停用旧当前标记并追加新版本，不覆盖历史行。
func (u *transactionUnit) putVersion(scope contextapp.Scope, entry, version, state string) {
	for i := range u.store.rows {
		row := &u.store.rows[i]
		if row.env == scope.Environment && row.tenant == scope.Tenant &&
			row.entry == entry && row.current {
			row.current, row.state = false, contextdomain.StateInvalidated
		}
	}
	u.store.rows = append(u.store.rows, transactionRow{env: scope.Environment,
		tenant: scope.Tenant, entry: entry, version: version, state: state, current: true})
}

func (u *transactionUnit) PutGlossaryVersion(_ context.Context, scope contextapp.Scope,
	row contextapp.GlossaryVersion) error {
	u.putVersion(scope, row.EntryID, row.VersionID, row.State)
	return nil
}

func (u *transactionUnit) PutMemoryVersion(_ context.Context, scope contextapp.Scope,
	row contextapp.MemoryVersion) error {
	u.putVersion(scope, row.EntryID, row.VersionID, row.State)
	return nil
}

// PutOperation 以原键唯一性兜底，重复键不得静默覆盖已确认命令。
func (u *transactionUnit) PutOperation(_ context.Context, _ contextapp.Scope,
	op contextapp.Operation) error {
	s := u.store
	key := op.Kind + ":" + op.IdempotencyKey
	if _, ok := s.ops[key]; ok {
		return specconst.ConflictState
	}
	if s.failPut {
		return specconst.DatabaseDown
	}
	s.ops[key] = op
	return nil
}

// ConfirmOperation 只在事务内把命令推进到 CONFIRMED 并附回执与最小审计意图。
func (u *transactionUnit) ConfirmOperation(_ context.Context, _ contextapp.Scope,
	id string, receipt []byte, audit string) error {
	for key, op := range u.store.ops {
		if op.OperationID == id {
			op.State, op.Receipt, op.AuditIntent = "CONFIRMED", receipt, audit
			u.store.ops[key] = op
			return nil
		}
	}
	return specconst.NotFound
}

// TestProductionContextStoreWiring 静态核对 production 组合根与三表事务登记坐标。
func TestProductionContextStoreWiring(t *testing.T) {
	cases := []struct {
		path   string
		tokens []string
	}{
		{"cmd/knowledge/routes.go", []string{"func productionPorts", "contextstore.New(db)",
			"contextstore.NewAdapter(store)", "contextapp.New(adapter, p.authority)"}},
		{"internal/infrastructure/contextstore/adapter.go", []string{"func (a *Adapter) Within",
			"PutOperation", "ConfirmOperation", "scope.Environment, scope.Tenant"}},
		{"internal/infrastructure/contextstore/glossary.go", []string{"demoteGlossary",
			"WHERE environment_ref = $1 AND tenant_id = $2 AND entry_id = $3 AND is_current"}},
		{"internal/infrastructure/contextstore/memory.go", []string{"demoteMemory",
			"WHERE environment_ref = $1 AND tenant_id = $2 AND entry_id = $3 AND is_current"}},
		{"internal/infrastructure/contextstore/operation.go", []string{"state = 'CONFIRMED'",
			"request_digest", "audit_intent", "uk_context_operation_idempotency"}},
		{"database/knowledge/schema.sql", []string{"uk_glossary_version_current",
			"uk_memory_version_current", "uk_context_operation_idempotency"}},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(repoRoot, c.path))
			if err != nil {
				t.Fatal(err)
			}
			for _, token := range c.tokens {
				if !strings.Contains(string(raw), token) {
					t.Fatalf("%s 缺少登记坐标: %s", c.path, token)
				}
			}
		})
	}
}

// txCreate 写入一条基线版本，返回其稳定标识与强标签。
func txCreate(t *testing.T, svc *contextapp.Service) (string, string) {
	t.Helper()
	cmd := contextapp.Command{Key: "key-tx-create", Digest: contextapp.DigestOf([]byte("key-tx-create"))}
	out, err := svc.CreateGlossary(context.Background(), txScope, cmd,
		contextdomain.GlossaryCreate{ScopeKind: contextdomain.ScopePersonal, ScopeRef: txScopeRef,
			Language: "zh-CN", Term: txTerm, Definition: "部署说明", SourceRef: txRef()})
	if err != nil {
		t.Fatal(err)
	}
	return out.EntryID, out.ETag
}

// TestTransactionRaceKeepsSingleCurrentVersion 并发纠正只留一条新当前版本且失败整笔回滚。
func TestTransactionRaceKeepsSingleCurrentVersion(t *testing.T) {
	st := &transactionStore{ops: map[string]contextapp.Operation{}}
	svc, err := contextapp.New(st, &testAuthority{})
	if err != nil {
		t.Fatal(err)
	}
	entry, tag := txCreate(t, svc)
	errs := make([]error, txConcurrent)
	var wg sync.WaitGroup
	for i := 0; i < txConcurrent; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			text := "更新后的说明"
			cmd := contextapp.Command{Key: "key-tx-update",
				Digest: contextapp.DigestOf([]byte("key-tx-update")), NeedsIfMatch: true,
				IfMatch: `"` + tag + `"`}
			_, errs[i] = svc.PatchGlossary(context.Background(), txScope, entry, cmd,
				contextdomain.GlossaryPatch{Definition: &text})
		}(i)
	}
	wg.Wait()
	ok, unexpected := 0, 0
	for _, got := range errs {
		if got == nil {
			ok++
		} else if got != specconst.ConflictState && got != specconst.Precondition {
			unexpected++
		}
	}
	st.mu.Lock()
	rows, ops := len(st.rows), len(st.ops)
	current, confirmed, audit := 0, 0, ""
	for _, row := range st.rows {
		if row.current {
			current++
		}
	}
	for _, op := range st.ops {
		if op.State == "CONFIRMED" && len(op.Receipt) != 0 &&
			strings.HasPrefix(op.RequestDigest, specconst.DigestPrefix) &&
			len(op.RequestDigest) == len(specconst.DigestPrefix)+specconst.DigestHexLen {
			confirmed++
		}
		if op.AuditIntent != "" {
			audit = op.AuditIntent
		}
	}
	st.mu.Unlock()
	if ok < 1 || unexpected != 0 || rows != 2 || current != 1 ||
		confirmed != 2 || audit == "" {
		t.Fatalf("并发纠正破坏唯一当前版本: 成功=%d 未登记=%d 行=%d 当前=%d 确认=%d 审计=%s 错误=%v",
			ok, unexpected, rows, current, confirmed, audit, errs)
	}
	beforeRows, beforeOps := rows, ops
	st.failPut = true
	_, err = svc.CreateGlossary(context.Background(), txScope,
		contextapp.Command{Key: "key-tx-fail", Digest: contextapp.DigestOf([]byte("key-tx-fail"))},
		contextdomain.GlossaryCreate{ScopeKind: contextdomain.ScopePersonal, ScopeRef: txScopeRef,
			Language: "zh-CN", Term: "回滚", Definition: "不落库", SourceRef: txRef()})
	st.mu.Lock()
	afterRows, afterOps := len(st.rows), len(st.ops)
	st.mu.Unlock()
	if err == nil || afterRows != beforeRows || afterOps != beforeOps {
		t.Fatalf("失败事务未整笔回滚: 错误=%v 行=%d/%d 命令=%d/%d",
			err, beforeRows, afterRows, beforeOps, afterOps)
	}
}

// TestRecoveryGapKeepsRangeUnreadable 独立权威水位缺口时范围不可读，旧正文不复活。
func TestRecoveryGapKeepsRangeUnreadable(t *testing.T) {
	st := &transactionStore{ops: map[string]contextapp.Operation{}}
	svc, err := contextapp.New(st, &testAuthority{})
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := txCreate(t, svc)
	// 模拟恢复水位缺口：当前标记未达权威水位，历史行仍在但一律失效。
	st.mu.Lock()
	for i := range st.rows {
		st.rows[i].current, st.rows[i].state = false, contextdomain.StateInvalidated
	}
	history := len(st.rows)
	st.mu.Unlock()
	item, tag, err := svc.GetGlossary(context.Background(), txScope, entry)
	if err != specconst.NotFound || tag != "" || item.Definition != "" || len(item.Synonyms) != 0 {
		t.Fatalf("缺口范围仍可读: %+v/%s/%v", item, tag, err)
	}
	page, err := svc.ListGlossary(context.Background(), txScope, contextapp.PageQuery{})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("缺口范围列表可读: %+v/%v", page, err)
	}
	st.mu.Lock()
	after := len(st.rows)
	st.mu.Unlock()
	if after != history {
		t.Fatal("恢复过程覆盖了历史行")
	}
	docs := []struct {
		path   string
		tokens []string
	}{
		{"docs/fixture-blockers.md", []string{"独立于待恢复副本的权威恢复日志", "隔离端到端", "模拟"}},
		{"docs/gate-pending.md", []string{"KDB_G_GATES", "GATE_PENDING"}},
	}
	for _, doc := range docs {
		t.Run(doc.path, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(repoRoot, doc.path))
			if err != nil {
				t.Fatal(err)
			}
			for _, token := range doc.tokens {
				if !strings.Contains(string(raw), token) {
					t.Fatalf("恢复阻塞或证据等级未登记: %s 缺 %s", doc.path, token)
				}
			}
		})
	}
}
