package contextapp

import (
	"context"
	"strings"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 读取类动作由在线权威逐次复核，不以持久回执充当当前授权。
const (
	actionGlossaryList = "GLOSSARY_LIST"
	actionGlossaryGet  = "GLOSSARY_GET"
)

// ListGlossary 只返回当前、可见、有效词项，next_cursor 固定为 null。
func (s *Service) ListGlossary(ctx context.Context, scope Scope,
	q PageQuery) (contextdomain.Page[contextdomain.GlossaryEntry], error) {
	out := contextdomain.Page[contextdomain.GlossaryEntry]{Items: []contextdomain.GlossaryEntry{}}
	if err := s.Authority.Verify(ctx, scope, actionGlossaryList); err != nil {
		return out, hideForbidden(err)
	}
	items, err := s.Store.ListGlossary(ctx, scope, q)
	if err != nil {
		return out, hideForbidden(err)
	}
	out.Items = items
	return out, nil
}

// GetGlossary 每次复核当前版本；失效或不可见不得返回历史正文。
func (s *Service) GetGlossary(ctx context.Context, scope Scope,
	id string) (contextdomain.GlossaryEntry, string, error) {
	var empty contextdomain.GlossaryEntry
	if err := s.Authority.Verify(ctx, scope, actionGlossaryGet); err != nil {
		return empty, "", hideForbidden(err)
	}
	item, err := s.Store.CurrentGlossary(ctx, scope, id)
	if err != nil || item.State != contextdomain.StateActive {
		return empty, "", specconst.NotFound
	}
	return item, item.VersionID, nil
}

// CreateGlossary 同范围同语言规范化词项唯一，版本与命令在同一事务切换。
func (s *Service) CreateGlossary(ctx context.Context, scope Scope, cmd Command,
	in contextdomain.GlossaryCreate) (Result, error) {
	if err := in.Validate(); err != nil {
		return Result{}, err
	}
	cmd.Op, cmd.ScopeKind, cmd.ApprovalRef = opGlossaryCreate, in.ScopeKind, in.ApprovalRef
	normalized := contextdomain.NormalizeTerm(in.Term)
	entry := stableID("gle-", cmd.Key+normalized)
	version := stableID("ver-", cmd.Digest)
	digest := versionDigest([]any{entry, version, normalized, in.Definition, in.Synonyms})
	item := contextdomain.GlossaryEntry{
		EntryID: entry, VersionID: version, Digest: digest, ScopeKind: in.ScopeKind,
		ScopeRef: in.ScopeRef, Language: in.Language, Term: strings.TrimSpace(in.Term),
		Definition: in.Definition, Synonyms: in.Synonyms, SourceRef: in.SourceRef,
		State: contextdomain.StateActive,
	}
	receipt, err := envelope(item)
	if err != nil {
		return Result{}, err
	}
	return s.commit(ctx, scope, cmd, func(u Unit) (outcome, error) {
		err := u.PutGlossaryVersion(ctx, scope, GlossaryVersion{
			EntryID: entry, VersionID: version, ScopeKind: string(in.ScopeKind),
			ScopeRef: in.ScopeRef, Language: in.Language, Term: item.Term,
			NormalizedTerm: normalized, Definition: in.Definition, Synonyms: in.Synonyms,
			SourceRef: in.SourceRef.ID, Digest: digest, ApprovalRef: cmd.ApprovalRef,
			State: contextdomain.StateActive, Current: true,
		})
		return outcome{Receipt: receipt, ETag: version, EntryID: entry, Created: true,
			Location: locationFor(cmd.Op, entry), Audit: "创建词库条目"}, err
	})
}

// PatchGlossary 内容修改与单独失效互斥；失效回执不含 definition 与 synonyms。
func (s *Service) PatchGlossary(ctx context.Context, scope Scope, id string, cmd Command,
	in contextdomain.GlossaryPatch) (Result, error) {
	if err := in.Validate(); err != nil {
		return Result{}, err
	}
	previous, _, err := s.GetGlossary(ctx, scope, id)
	if err != nil {
		return Result{}, err
	}
	cmd.Op, cmd.EntryID, cmd.ScopeKind = opGlossaryUpdate, id, previous.ScopeKind
	cmd.ApprovalRef, cmd.NeedsIfMatch = in.ApprovalRef, true
	if in.IsInvalidation() {
		cmd.Op = opGlossaryInvalid
		return s.invalidateGlossary(ctx, scope, cmd, previous)
	}
	return s.updateGlossary(ctx, scope, cmd, previous, in)
}

// updateGlossary 只编排：版本推进与内容不变量由领域方法维护。
func (s *Service) updateGlossary(ctx context.Context, scope Scope, cmd Command,
	prev contextdomain.GlossaryEntry, in contextdomain.GlossaryPatch) (Result, error) {
	version := stableID("ver-", cmd.Digest)
	item, _, err := prev.NextVersion(version,
		versionDigest([]any{prev.EntryID, version, effectiveDefinition(prev, in)}),
		contextdomain.GlossaryContentChange{
			Definition: in.Definition, Synonyms: in.Synonyms, SourceRef: in.SourceRef,
		})
	if err != nil {
		return Result{}, err
	}
	receipt, err := envelope(item)
	if err != nil {
		return Result{}, err
	}
	return s.commit(ctx, scope, cmd, func(u Unit) (outcome, error) {
		err := u.PutGlossaryVersion(ctx, scope, GlossaryVersion{
			EntryID: item.EntryID, VersionID: item.VersionID, ScopeKind: string(item.ScopeKind),
			ScopeRef: item.ScopeRef, Language: item.Language, Term: item.Term,
			NormalizedTerm: contextdomain.NormalizeTerm(item.Term), Definition: item.Definition,
			Synonyms: item.Synonyms, SourceRef: item.SourceRef.ID, Digest: item.Digest,
			ApprovalRef: cmd.ApprovalRef, State: contextdomain.StateActive, Current: true,
		})
		return outcome{Receipt: receipt, ETag: item.VersionID, EntryID: item.EntryID,
			Location: locationFor(cmd.Op, item.EntryID), Audit: "修改词库条目"}, err
	})
}

// effectiveDefinition 返回修改后生效的正文，供权威版本摘要保持与回执一致。
func effectiveDefinition(prev contextdomain.GlossaryEntry,
	in contextdomain.GlossaryPatch) string {
	if in.Definition != nil {
		return *in.Definition
	}
	return prev.Definition
}

// invalidateGlossary 只编排；失效回执的最小元数据由领域方法保证。
func (s *Service) invalidateGlossary(ctx context.Context, scope Scope, cmd Command,
	prev contextdomain.GlossaryEntry) (Result, error) {
	version := stableID("ver-", cmd.Digest)
	item, _, err := prev.Invalidate(version, versionDigest([]any{prev.EntryID, cmd.Digest}))
	if err != nil {
		return Result{}, err
	}
	receipt, err := envelope(item)
	if err != nil {
		return Result{}, err
	}
	return s.commit(ctx, scope, cmd, func(u Unit) (outcome, error) {
		err := u.PutGlossaryVersion(ctx, scope, GlossaryVersion{
			EntryID: item.EntryID, VersionID: item.VersionID, ScopeKind: string(item.ScopeKind),
			ScopeRef: item.ScopeRef, Language: item.Language, Term: item.Term,
			NormalizedTerm: contextdomain.NormalizeTerm(item.Term), Digest: item.Digest,
			SourceRef: item.SourceRef.ID, ApprovalRef: cmd.ApprovalRef,
			State: contextdomain.StateInvalidated, InvalidatedAt: invalidatedNow(),
		})
		return outcome{Receipt: receipt, ETag: item.VersionID, EntryID: item.EntryID,
			Location: locationFor(cmd.Op, item.EntryID), Audit: "失效词库条目"}, err
	})
}
