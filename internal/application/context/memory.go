package contextapp

import (
	"context"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 记忆读取动作由在线权威逐次复核，回执不替代当前许可。
const (
	actionMemoryList = "MEMORY_LIST"
	actionMemoryGet  = "MEMORY_GET"
)

// ListMemory 只返回当前、可见、有效版本，next_cursor 固定为 null。
func (s *Service) ListMemory(ctx context.Context, scope Scope,
	q PageQuery) (contextdomain.Page[contextdomain.MemoryEntry], error) {
	out := contextdomain.Page[contextdomain.MemoryEntry]{Items: []contextdomain.MemoryEntry{}}
	if err := s.Authority.Verify(ctx, scope, actionMemoryList); err != nil {
		return out, hideForbidden(err)
	}
	items, err := s.Store.ListMemory(ctx, scope, q)
	if err != nil {
		return out, hideForbidden(err)
	}
	out.Items = items
	return out, nil
}

// GetMemory 每次复核当前版本；失效或过期不得返回历史正文。
func (s *Service) GetMemory(ctx context.Context, scope Scope,
	id string) (contextdomain.MemoryEntry, string, error) {
	var empty contextdomain.MemoryEntry
	if err := s.Authority.Verify(ctx, scope, actionMemoryGet); err != nil {
		return empty, "", hideForbidden(err)
	}
	item, err := s.Store.CurrentMemory(ctx, scope, id)
	if err != nil || item.State != contextdomain.StateActive {
		return empty, "", specconst.NotFound
	}
	return item, item.VersionID, nil
}

// CreateMemory 内容引用与内联短文本恰一；可信员工确认分支同事务生成来源 Ref。
func (s *Service) CreateMemory(ctx context.Context, scope Scope, cmd Command,
	in contextdomain.MemoryCreate) (Result, error) {
	if err := in.Validate(); err != nil {
		return Result{}, err
	}
	cmd.Op, cmd.ScopeKind, cmd.ApprovalRef = opMemoryCreate, in.ScopeKind, in.ApprovalRef
	entry, version := stableID("mem-", cmd.Key), stableID("ver-", cmd.Digest)
	source := derivedRef("src-", cmd.Key+cmd.Digest)
	if in.SourceRef != nil {
		source = *in.SourceRef
	}
	contentRef := derivedRef("cnt-", cmd.Key+cmd.Digest)
	if in.ContentRef != nil {
		contentRef = *in.ContentRef
	}
	content := ""
	if in.Content != nil {
		content = *in.Content
	}
	item := contextdomain.MemoryEntry{
		EntryID: entry, VersionID: version, Digest: versionDigest([]any{entry, version, content}),
		ScopeKind: in.ScopeKind, ScopeRef: in.ScopeRef, SourceRef: source,
		ContentRef: contentRef, Content: content, Confidence: in.Confidence,
		ExpiresAt: in.ExpiresAt, State: contextdomain.StateActive,
	}
	receipt, err := envelope(item)
	if err != nil {
		return Result{}, err
	}
	return s.commit(ctx, scope, cmd, func(u Unit) (outcome, error) {
		err := u.PutMemoryVersion(ctx, scope, memoryVersionFrom(cmd, item))
		return outcome{Receipt: receipt, ETag: version, EntryID: entry, Created: true,
			Location: locationFor(cmd.Op, entry), Audit: "创建记忆条目"}, err
	})
}

// memoryVersionFrom 把对外投影映射为仓储可写快照，正文摘要独立计算。
func memoryVersionFrom(cmd Command, item contextdomain.MemoryEntry) MemoryVersion {
	out := MemoryVersion{
		EntryID: item.EntryID, VersionID: item.VersionID, ScopeKind: string(item.ScopeKind),
		ScopeRef: item.ScopeRef, SourceRef: item.SourceRef.ID, ContentRef: item.ContentRef.ID,
		Content: item.Content, Digest: item.Digest, Confidence: item.Confidence,
		ExpiresAt: item.ExpiresAt, State: item.State, ApprovalRef: cmd.ApprovalRef, Current: true,
	}
	if item.Content != "" {
		out.ContentDigest = DigestOf([]byte(item.Content))
	}
	return out
}

// derivedRef 由稳定原键生成三字段来源 Ref，不新增确认表或凭据列。
func derivedRef(prefix, seed string) contextdomain.Ref {
	id := stableID(prefix, seed)
	return contextdomain.Ref{ID: id, VersionID: stableID("ver-", seed),
		Digest: versionDigest([]any{prefix, seed})}
}

// CorrectMemory 沿用原范围、期限与置信度，以强标签条件写生成新版本。
func (s *Service) CorrectMemory(ctx context.Context, scope Scope, id string, cmd Command,
	in contextdomain.MemoryCorrection) (Result, error) {
	if err := in.Validate(); err != nil {
		return Result{}, err
	}
	prev, _, err := s.GetMemory(ctx, scope, id)
	if err != nil {
		return Result{}, err
	}
	cmd.Op, cmd.EntryID, cmd.ScopeKind = opMemoryCorrect, id, prev.ScopeKind
	cmd.ApprovalRef, cmd.NeedsIfMatch, cmd.Memory = in.ApprovalRef, true, true
	version := stableID("ver-", cmd.Digest)
	content := ""
	if in.Content != nil {
		content = *in.Content
	}
	revision, err := prev.Correct(version,
		versionDigest([]any{prev.EntryID, version, content}),
		contextdomain.MemoryContentChange{
			Content: in.Content, ContentRef: in.ContentRef, SourceRef: in.SourceRef,
		})
	if err != nil {
		return Result{}, err
	}
	receipt, err := envelope(revision.Receipt)
	if err != nil {
		return Result{}, err
	}
	return s.commit(ctx, scope, cmd, func(u Unit) (outcome, error) {
		writeErr := u.PutMemoryVersion(ctx, scope, memoryVersionFrom(cmd, revision.Stored))
		return outcome{Receipt: receipt, ETag: revision.Transition.NextVersionID,
			EntryID:  revision.Receipt.EntryID,
			Location: locationFor(cmd.Op, revision.Receipt.EntryID), Audit: "纠正记忆条目"}, writeErr
	})
}

// InvalidateMemory 普通 BFF 分支：强标签与批准条件缺一不可，回执不含 content。
func (s *Service) InvalidateMemory(ctx context.Context, scope Scope, id string, cmd Command,
	in contextdomain.MemoryInvalidation) (Result, error) {
	prev, _, err := s.GetMemory(ctx, scope, id)
	if err != nil {
		return Result{}, err
	}
	in.FromAuthority = false
	if err = in.Validate(); err != nil {
		return Result{}, err
	}
	cmd.Op, cmd.EntryID, cmd.ScopeKind = opMemoryInvalid, id, prev.ScopeKind
	cmd.ApprovalRef, cmd.NeedsIfMatch, cmd.Memory = in.ApprovalRef, true, true
	return s.writeInvalidation(ctx, scope, cmd, prev, "")
}

// InvalidateMemoryBySourceEvent 独立源权威分支：先在线核验实际源修订再条件写。
func (s *Service) InvalidateMemoryBySourceEvent(ctx context.Context, scope Scope, id string,
	cmd Command, in contextdomain.MemoryInvalidation) (Result, error) {
	in.FromAuthority = true
	if err := in.Validate(); err != nil {
		return Result{}, err
	}
	if err := s.Authority.VerifySourceRevision(ctx, scope, in.SourceEventID, id); err != nil {
		return Result{}, err
	}
	prev, _, err := s.GetMemory(ctx, scope, id)
	if err != nil {
		return Result{}, err
	}
	cmd.Op, cmd.EntryID, cmd.SkipApproval = opMemoryInvalid, id, true
	return s.writeInvalidation(ctx, scope, cmd, prev, in.SourceEventID)
}

// writeInvalidation 两个分支共用最小元数据回执；事件坐标只由源权威给出。
func (s *Service) writeInvalidation(ctx context.Context, scope Scope, cmd Command,
	prev contextdomain.MemoryEntry, event string) (Result, error) {
	version := stableID("ver-", cmd.Digest)
	revision, err := prev.Invalidate(version,
		versionDigest([]any{prev.EntryID, version, event}))
	if err != nil {
		return Result{}, err
	}
	receipt, err := envelope(revision.Receipt)
	if err != nil {
		return Result{}, err
	}
	return s.commit(ctx, scope, cmd, func(u Unit) (outcome, error) {
		row := memoryVersionFrom(cmd, revision.Stored)
		row.State, row.Content, row.Current = contextdomain.StateInvalidated, "", false
		row.SourceEventID, row.InvalidatedAt, row.ContentDigest = event, invalidatedNow(), ""
		writeErr := u.PutMemoryVersion(ctx, scope, row)
		return outcome{Receipt: receipt, ETag: revision.Transition.NextVersionID,
			EntryID:  revision.Receipt.EntryID,
			Location: locationFor(cmd.Op, revision.Receipt.EntryID), Audit: "失效记忆条目"}, writeErr
	})
}
