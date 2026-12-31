// Package contextdomain 保存企业上下文领域的纯契约与边界校验。
// 本包不依赖应用、基础设施、传输层或数据库，全部规则可离线表驱动验证。
package contextdomain

import "github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"

// ScopeKind 是范围类型枚举，决定是否需要批准且不允许自报提升。
type ScopeKind string

// 范围枚举取值与上下文附件 §1 一致。
const (
	ScopePersonal   ScopeKind = "PERSONAL"
	ScopeTeam       ScopeKind = "TEAM"
	ScopeEnterprise ScopeKind = "ENTERPRISE"
	ScopeProject    ScopeKind = "PROJECT"
)

// 生命周期状态由权威写入，客户端只能请求失效而不能自报激活。
const (
	StateActive      = "ACTIVE"
	StateInvalidated = "INVALIDATED"
	StateExpired     = "EXPIRED"
)

// Ref 是精确版本引用；digest 为权威版本摘要，不是片段正文摘要。
type Ref struct {
	ID        string `json:"id"`
	VersionID string `json:"version_id"`
	Digest    string `json:"digest"`
}

// GlossaryEntry 是对外词库详情；失效回执不得携带 definition 或 synonyms。
type GlossaryEntry struct {
	EntryID    string    `json:"entry_id"`
	VersionID  string    `json:"version_id"`
	Digest     string    `json:"digest"`
	ScopeKind  ScopeKind `json:"scope_kind"`
	ScopeRef   string    `json:"scope_ref"`
	Language   string    `json:"language"`
	Term       string    `json:"term"`
	Definition string    `json:"definition,omitempty"`
	Synonyms   []string  `json:"synonyms,omitempty"`
	SourceRef  Ref       `json:"source_ref"`
	State      string    `json:"state"`
}

// MemoryEntry 是对外记忆详情；失效或不可见时不得返回 content。
type MemoryEntry struct {
	EntryID    string    `json:"entry_id"`
	VersionID  string    `json:"version_id"`
	Digest     string    `json:"digest"`
	ScopeKind  ScopeKind `json:"scope_kind"`
	ScopeRef   string    `json:"scope_ref"`
	SourceRef  Ref       `json:"source_ref"`
	ContentRef Ref       `json:"content_ref"`
	Content    string    `json:"content,omitempty"`
	Confidence string    `json:"confidence"`
	ExpiresAt  string    `json:"expires_at"`
	State      string    `json:"state"`
}

// Page 是分页投影；next_cursor 为 null 时不代表存在后续页。
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// ContextItem 是解析出的单条候选，KNOWLEDGE 必须带可复核的引用 ID。
type ContextItem struct {
	Ref           Ref    `json:"ref"`
	Kind          string `json:"kind"`
	Content       string `json:"content"`
	ContentDigest string `json:"content_digest"`
	CitationID    string `json:"citation_id,omitempty"`
	Priority      int    `json:"priority"`
}

// ContextCandidates 是只读解析的唯一响应形状，不含 Location、清单或游标。
type ContextCandidates struct {
	ContextRef     string        `json:"context_ref"`
	Items          []ContextItem `json:"items"`
	PolicyRevision string        `json:"policy_revision"`
	ExpiresAt      string        `json:"expires_at"`
}

// 候选类别枚举；一次解析最多选择三类且不得重复。
const (
	KindGlossary  = "GLOSSARY"
	KindMemory    = "MEMORY"
	KindKnowledge = "KNOWLEDGE"
)

// EffectivePageLimit 返回分页上限；省略时取契约默认值。
func EffectivePageLimit(limit *int) int {
	if limit == nil {
		return specconst.DefaultPageLimit
	}
	return *limit
}
