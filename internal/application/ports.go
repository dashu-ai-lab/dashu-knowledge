// Package application 定义用例与其所需窄端口；具体实现由基础设施注入。
// 本包不导入 transport 或 infrastructure，避免依赖反向渗入核心规则。
package application

import (
	"context"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
)

// Principal 只承载可信认证结果，租户、环境与主体不接受请求自报。
type Principal struct {
	Tenant, Environment, Client, Subject, Project string
	EmployeeDelegated                             bool
}

// Credentials 传给 Identity 适配器的是短期服务凭据与精确动作。
type Credentials struct{ Bearer, Delegation, Action string }

// Authenticator 是在线验真端口：受众、服务身份、环境、动作与委托一并核验。
type Authenticator interface {
	Authenticate(context.Context, Credentials) (Principal, error)
}

// Binding 是可信执行上下文给出的预期资源版本，不是请求自报的资源 ID。
type Binding struct {
	ResourceID, VersionID, Digest, Group string
}

// BindingAuthority 只从可信执行绑定取值，缺证必须阻断而非取当前版。
type BindingAuthority interface {
	Expected(context.Context, Principal, []string) ([]Binding, error)
}

// Permit 是资源发现/使用权限与源 ACL 的当前裁决，含组合资格信息。
type Permit struct {
	Allowed, RequireEmployee bool
	Documents                []string
	Groups                   []string
	Incompatible, Verifiable bool
	PolicyRevision           string
}

// ResourceAuthority 拥有源 ACL、可见性与组合资格事实；依赖故障须显式返回错误。
type ResourceAuthority interface {
	PermitSearch(context.Context, Principal, []Binding) (Permit, error)
}

// Candidate 只是索引给出的未信任候选，不能直接贡献标题、片段或引用。
type Candidate struct {
	ID, VersionID, Digest, Group, SourceRef, FragmentRef, DatasetID string
}

// SearchRequest 是发给锁定 RAGFlow 版本的原生检索输入，不接受客户端厂商配置。
type SearchRequest struct {
	Group      string
	DatasetIDs []string
	Question   string
	Limit      int
}

// RetrievalIndex 每个可共同检索组只调用一次，保留原生候选顺序。
type RetrievalIndex interface {
	Search(context.Context, Principal, SearchRequest) ([]Candidate, error)
}

// CitationProjection 在返回前按当前主体、精确版本与摘要复核；不可见即 404001。
type CitationProjection interface {
	Project(context.Context, Principal, Candidate) (knowledge.Citation, error)
	Resolve(context.Context, Principal, string) (Candidate, error)
}
