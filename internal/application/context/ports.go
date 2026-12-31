// Package contextapp 实现上下文维护与只读解析用例，不直接操作数据库或 HTTP。
// 事务边界由本包划定，仓储只提供窄端口并映射权威裁决结果。
package contextapp

import (
	"context"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
)

// Scope 是认证结果派生的可信作用域，不接受请求自报。
type Scope struct {
	Environment, Tenant, Actor, Project string
}

// PageQuery 是分页读的已校验条件，游标与主体绑定由权威侧复核。
type PageQuery struct {
	Kind, Ref, Language, Query, Cursor string
	Limit                              int
}

// Operation 是原键查证与同事务写入的持久命令快照。
type Operation struct {
	OperationID, Kind, State, EntryID, VersionID, Actor string
	IdempotencyKey, RequestDigest, AuditIntent          string
	Receipt                                             []byte
}

// GlossaryVersion 是一次词库版本写入，规范化词项由服务端给出。
type GlossaryVersion struct {
	EntryID, VersionID, ScopeKind, ScopeRef, Language   string
	Term, NormalizedTerm, Definition, SourceRef, Digest string
	Synonyms                                            []string
	ApprovalRef, State, InvalidatedAt                   string
	Current                                             bool
}

// MemoryVersion 是一次记忆版本写入，正文与外部引用恰一。
type MemoryVersion struct {
	EntryID, VersionID, ScopeKind, ScopeRef, SourceRef string
	ContentRef, Content, ContentDigest, Digest         string
	Confidence, ExpiresAt, State, ApprovalRef          string
	SourceEventID, InvalidatedAt                       string
	Current                                            bool
}

// Unit 是事务内的写入端口，不暴露 *sql.Tx 或连接池。
type Unit interface {
	PutGlossaryVersion(context.Context, Scope, GlossaryVersion) error
	PutMemoryVersion(context.Context, Scope, MemoryVersion) error
	PutOperation(context.Context, Scope, Operation) error
	ConfirmOperation(context.Context, Scope, string, []byte, string) error
}

// Store 提供事务能力、原键查证与只读当前版本/列表投影。
type Store interface {
	Within(context.Context, func(Unit) error) error
	OperationByKey(context.Context, Scope, string, string) (Operation, error)
	CurrentGlossary(context.Context, Scope, string) (contextdomain.GlossaryEntry, error)
	ListGlossary(context.Context, Scope, PageQuery) ([]contextdomain.GlossaryEntry, error)
	CurrentMemory(context.Context, Scope, string) (contextdomain.MemoryEntry, error)
	ListMemory(context.Context, Scope, PageQuery) ([]contextdomain.MemoryEntry, error)
}

// Authority 是在线权限、批准绑定与可信源修订的权威端口。
type Authority interface {
	Verify(context.Context, Scope, string) error
	ConsumeApproval(context.Context, Scope, string, string) error
	VerifySourceRevision(context.Context, Scope, string, string) error
}

// Command 是写命令的公共前置条件，不含请求正文。
type Command struct {
	Op, Key, Digest                    string
	EntryID                            string
	ScopeKind                          contextdomain.ScopeKind
	ApprovalRef, IfMatch               string
	NeedsIfMatch, Memory, SkipApproval bool
}

// Result 是可重放回执与对外条件头，失效回执不含正文。
type Result struct {
	Receipt  []byte
	ETag     string
	EntryID  string
	Location string
	Created  bool
}
