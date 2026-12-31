package contextdomain

import (
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// VersionTransition 是一次版本推进的值对象：旧版停用、新版成为唯一当前版本。
// 领域不允许覆盖历史行或同时存在两个当前版本，事务与唯一索引只在存储侧兜底。
type VersionTransition struct {
	PreviousVersionID, NextVersionID, NextDigest string
}

// Validate 要求版本确实推进、摘要格式合法，杜绝原地改写历史。
func (v VersionTransition) Validate() error {
	if !knowledge.ValidID(v.PreviousVersionID) || !knowledge.ValidID(v.NextVersionID) ||
		!knowledge.ValidDigest(v.NextDigest) || v.PreviousVersionID == v.NextVersionID {
		return specconst.ConflictState
	}
	return nil
}

// GlossaryContentChange 只承载允许修改的内容字段；nil 表示沿用原值。
type GlossaryContentChange struct {
	Definition *string
	Synonyms   *[]string
	SourceRef  *Ref
}

// MemoryContentChange 只承载允许纠正的内容字段；正文与引用恰一由请求规则先行校验。
type MemoryContentChange struct {
	Content    *string
	ContentRef *Ref
	SourceRef  *Ref
}

// MemoryRevision 把对外回执与持久化内容分离：纠正和失效回执不得带正文。
type MemoryRevision struct {
	Receipt    MemoryEntry
	Stored     MemoryEntry
	Transition VersionTransition
}

// NextVersion 生成下一个有效词库版本，沿用稳定标识、范围、语言与词项。
func (e GlossaryEntry) NextVersion(nextVersionID, nextDigest string,
	change GlossaryContentChange) (GlossaryEntry, VersionTransition, error) {
	transition := VersionTransition{e.VersionID, nextVersionID, nextDigest}
	if err := transition.Validate(); err != nil || e.State != StateActive {
		return GlossaryEntry{}, VersionTransition{}, specconst.ConflictState
	}
	next := e
	if change.Definition != nil {
		next.Definition = *change.Definition
	}
	if change.Synonyms != nil {
		next.Synonyms = *change.Synonyms
	}
	if change.SourceRef != nil {
		next.SourceRef = *change.SourceRef
	}
	next.VersionID, next.Digest, next.State = nextVersionID, nextDigest, StateActive
	if !ValidText(next.Definition) || !ValidRef(next.SourceRef) {
		return GlossaryEntry{}, VersionTransition{}, specconst.Invalid
	}
	return next, transition, nil
}

// Invalidate 生成只含最小元数据的失效版本，不带 definition 或 synonyms。
func (e GlossaryEntry) Invalidate(nextVersionID, nextDigest string) (
	GlossaryEntry, VersionTransition, error) {
	transition := VersionTransition{e.VersionID, nextVersionID, nextDigest}
	if err := transition.Validate(); err != nil || e.State != StateActive {
		return GlossaryEntry{}, VersionTransition{}, specconst.ConflictState
	}
	return GlossaryEntry{
		EntryID: e.EntryID, VersionID: nextVersionID, Digest: nextDigest,
		ScopeKind: e.ScopeKind, ScopeRef: e.ScopeRef, Language: e.Language,
		Term: e.Term, SourceRef: e.SourceRef, State: StateInvalidated,
	}, transition, nil
}

// Correct 沿用原范围、期限与置信度生成新版本；回执不含旧正文或新正文。
func (e MemoryEntry) Correct(nextVersionID, nextDigest string,
	change MemoryContentChange) (MemoryRevision, error) {
	transition := VersionTransition{e.VersionID, nextVersionID, nextDigest}
	if err := transition.Validate(); err != nil || e.State != StateActive {
		return MemoryRevision{}, specconst.ConflictState
	}
	if (change.Content == nil) == (change.ContentRef == nil) {
		return MemoryRevision{}, specconst.Invalid
	}
	stored := e
	if change.Content != nil {
		stored.Content = *change.Content
	} else {
		stored.Content = ""
		stored.ContentRef = *change.ContentRef
	}
	if change.SourceRef != nil {
		stored.SourceRef = *change.SourceRef
	}
	stored.VersionID, stored.Digest, stored.State = nextVersionID, nextDigest, StateActive
	receipt := stored
	receipt.Content = ""
	return MemoryRevision{Receipt: receipt, Stored: stored, Transition: transition}, nil
}

// Invalidate 生成失效版本；回执与持久化内容都不含旧正文。
func (e MemoryEntry) Invalidate(nextVersionID, nextDigest string) (MemoryRevision, error) {
	transition := VersionTransition{e.VersionID, nextVersionID, nextDigest}
	if err := transition.Validate(); err != nil || e.State != StateActive {
		return MemoryRevision{}, specconst.ConflictState
	}
	stored := e
	stored.VersionID, stored.Digest = nextVersionID, nextDigest
	stored.Content, stored.State = "", StateInvalidated
	return MemoryRevision{Receipt: stored, Stored: stored, Transition: transition}, nil
}
