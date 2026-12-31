package contextstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// Adapter 把三表仓储映射为应用用例声明的窄端口，不把 *sql.DB 传出基础设施层。
type Adapter struct{ store *Store }

// NewAdapter 要求仓储已由组合根构造，避免适配器自行读取 DSN。
func NewAdapter(store *Store) (*Adapter, error) {
	if store == nil {
		return nil, fmt.Errorf("%w: 上下文端口适配需要注入仓储", specconst.Internal)
	}
	return &Adapter{store: store}, nil
}

type unitAdapter struct{ unit *Unit }

// Within 由应用用例划定事务边界；本方法只提供事务能力。
func (a *Adapter) Within(ctx context.Context, fn func(contextapp.Unit) error) error {
	return a.store.Within(ctx, func(u *Unit) error { return fn(&unitAdapter{unit: u}) })
}

// OperationByKey 查无命令时返回应用哨兵，避免 database/sql 错误语义渗入用例。
func (a *Adapter) OperationByKey(ctx context.Context, scope contextapp.Scope, op,
	key string) (contextapp.Operation, error) {
	got, err := a.store.OperationByKey(ctx, scope.Environment, scope.Tenant, scope.Actor, op, key)
	if errors.Is(err, sql.ErrNoRows) {
		return contextapp.Operation{}, contextapp.ErrNoOperation
	}
	if err != nil {
		return contextapp.Operation{}, err
	}
	return contextapp.Operation{
		OperationID: got.OperationID, Kind: got.Kind, State: got.State,
		EntryID: got.EntryID, VersionID: got.VersionID, Actor: got.ActorRef,
		IdempotencyKey: got.IdempotencyKey, RequestDigest: got.RequestDigest,
		AuditIntent: got.AuditIntent, Receipt: got.Receipt,
	}, nil
}

// CurrentGlossary 把只读投影换算为领域详情，缺行统一按不可见处理。
func (a *Adapter) CurrentGlossary(ctx context.Context, scope contextapp.Scope,
	id string) (contextdomain.GlossaryEntry, error) {
	got, err := a.store.CurrentGlossary(ctx, scope.Environment, scope.Tenant, id)
	if errors.Is(err, sql.ErrNoRows) {
		return contextdomain.GlossaryEntry{}, specconst.NotFound
	}
	if err != nil {
		return contextdomain.GlossaryEntry{}, err
	}
	return glossaryEntryOf(got), nil
}

// ListGlossary 只按已校验的范围与分页条件读取当前有效版本。
func (a *Adapter) ListGlossary(ctx context.Context, scope contextapp.Scope,
	q contextapp.PageQuery) ([]contextdomain.GlossaryEntry, error) {
	rows, err := a.store.ListGlossary(ctx, scope.Environment, scope.Tenant, q.Kind, q.Ref,
		sinceOf(q.Cursor), q.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]contextdomain.GlossaryEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, glossaryEntryOf(row))
	}
	return out, nil
}

// CurrentMemory 失效与过期正文不由普通读路径复活。
func (a *Adapter) CurrentMemory(ctx context.Context, scope contextapp.Scope,
	id string) (contextdomain.MemoryEntry, error) {
	got, err := a.store.CurrentMemory(ctx, scope.Environment, scope.Tenant, id)
	if errors.Is(err, sql.ErrNoRows) {
		return contextdomain.MemoryEntry{}, specconst.NotFound
	}
	if err != nil {
		return contextdomain.MemoryEntry{}, err
	}
	return memoryEntryOf(got), nil
}

// ListMemory 与词库共用游标与分页上界，不跨类别混合读取。
func (a *Adapter) ListMemory(ctx context.Context, scope contextapp.Scope,
	q contextapp.PageQuery) ([]contextdomain.MemoryEntry, error) {
	rows, err := a.store.ListMemory(ctx, scope.Environment, scope.Tenant, q.Kind, q.Ref,
		sinceOf(q.Cursor), q.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]contextdomain.MemoryEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, memoryEntryOf(row))
	}
	return out, nil
}

func sinceOf(cursor string) string {
	if cursor == "" {
		return specconst.EpochUTC
	}
	return cursor
}

func refOf(id, version, digest string) contextdomain.Ref {
	return contextdomain.Ref{ID: id, VersionID: version, Digest: digest}
}

func glossaryEntryOf(v GlossaryView) contextdomain.GlossaryEntry {
	synonyms := []string{}
	if len(v.Synonyms) > 0 {
		_ = json.Unmarshal(v.Synonyms, &synonyms)
	}
	return contextdomain.GlossaryEntry{
		EntryID: v.EntryID, VersionID: v.VersionID, Digest: v.Digest,
		ScopeKind: contextdomain.ScopeKind(v.ScopeKind), ScopeRef: v.ScopeRef,
		Language: v.Language, Term: v.Term, Definition: v.Definition, Synonyms: synonyms,
		SourceRef: refOf(v.SourceRef, v.VersionID, v.Digest), State: v.State,
	}
}

func memoryEntryOf(v MemoryView) contextdomain.MemoryEntry {
	return contextdomain.MemoryEntry{
		EntryID: v.EntryID, VersionID: v.VersionID, Digest: v.Digest,
		ScopeKind: contextdomain.ScopeKind(v.ScopeKind), ScopeRef: v.ScopeRef,
		SourceRef:  refOf(v.ContentRef, v.VersionID, v.Digest),
		ContentRef: refOf(v.ContentRef, v.VersionID, v.Digest), Content: v.Content,
		Confidence: v.Confidence, ExpiresAt: v.ExpiresAt, State: v.State,
	}
}

// PutGlossaryVersion 把应用快照映射为三表仓储的行，同事务切换当前标记。
func (u *unitAdapter) PutGlossaryVersion(ctx context.Context, scope contextapp.Scope,
	row contextapp.GlossaryVersion) error {
	synonyms, err := json.Marshal(row.Synonyms)
	if err != nil {
		return fmt.Errorf("%w: 词库同义词序列化失败", specconst.Internal)
	}
	return u.unit.CreateGlossary(ctx, GlossaryRow{
		Environment: scope.Environment, Tenant: scope.Tenant, EntryID: row.EntryID,
		VersionID: row.VersionID, ScopeKind: row.ScopeKind, ScopeRef: row.ScopeRef,
		Language: row.Language, Term: row.Term, NormalizedTerm: row.NormalizedTerm,
		Definition: row.Definition, Synonyms: synonyms, SourceRef: row.SourceRef,
		Digest: row.Digest, Current: row.Current, State: row.State,
		ApprovalRef: row.ApprovalRef, InvalidatedAt: optionalTime(row.InvalidatedAt),
	})
}

// PutMemoryVersion 正文与引用恰一由数据库 CHECK 兜底，仓储不复制裁决。
func (u *unitAdapter) PutMemoryVersion(ctx context.Context, scope contextapp.Scope,
	row contextapp.MemoryVersion) error {
	return u.unit.CreateMemory(ctx, MemoryRow{
		Environment: scope.Environment, Tenant: scope.Tenant, EntryID: row.EntryID,
		VersionID: row.VersionID, ScopeKind: row.ScopeKind, ScopeRef: row.ScopeRef,
		SourceRef: row.SourceRef, ContentRef: row.ContentRef, Content: row.Content,
		ContentDigest: row.ContentDigest, Digest: row.Digest, Confidence: row.Confidence,
		ExpiresAt: row.ExpiresAt, Current: row.Current, State: row.State,
		SourceEventID: row.SourceEventID, ApprovalRef: row.ApprovalRef,
		InvalidatedAt: optionalTime(row.InvalidatedAt),
	})
}

// PutOperation 与版本切换同事务落原键与请求摘要，不写请求正文。
func (u *unitAdapter) PutOperation(ctx context.Context, scope contextapp.Scope,
	op contextapp.Operation) error {
	return u.unit.PutOperation(ctx, OperationRow{
		Environment: scope.Environment, Tenant: scope.Tenant, OperationID: op.OperationID,
		Kind: op.Kind, State: op.State, EntryID: op.EntryID, VersionID: op.VersionID,
		ActorRef: op.Actor, IdempotencyKey: op.IdempotencyKey,
		RequestDigest: op.RequestDigest, AuditIntent: op.AuditIntent,
	})
}

// ConfirmOperation 状态、回执与审计意图同事务写入，CONFIRMED 无回执由 SQL 拒绝。
func (u *unitAdapter) ConfirmOperation(ctx context.Context, scope contextapp.Scope,
	id string, receipt []byte, audit string) error {
	return u.unit.ConfirmOperation(ctx, scope.Environment, scope.Tenant, id, receipt, audit)
}

func optionalTime(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
