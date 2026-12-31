// Package knowledgeaccess 是两项知识访问迁移操作的 HTTP 入口适配层。
// 本包只解析协议形状、映射鉴权与错误，不实现检索业务规则或访问数据库。
package knowledgeaccess

import (
	"context"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

const (
	retrievalPath = "/internal/v1/knowledge/retrievals"
	citationPath  = "/internal/v1/knowledge/citations/{citation_id}"
)

// 逐操作标识用于查动作白名单，避免用路径字符串充当授权事实。
const (
	retrievalOp = "retrieveAuthorizedKnowledge"
	citationOp  = "readAuthorizedCitation"
)

// 应用层类型以别名复用，入口层不另立第二套主体或凭据模型。
type Principal = application.Principal
type Credentials = application.Credentials
type Authenticator = application.Authenticator

// RetrievalPort 与 CitationPort 是应用层用例的窄接口，避免入口层反向依赖实现。
type RetrievalPort interface {
	Retrieve(context.Context, Principal, knowledge.RetrievalInput) (knowledge.CitationList, error)
}
type CitationPort interface {
	ReadCitation(context.Context, Principal, string) (knowledge.Citation, error)
}

// Service 组合传输所需端口；Actions 是逐操作动作白名单，未登记即拒绝。
type Service struct {
	Auth      Authenticator
	Retrieval RetrievalPort
	Citations CitationPort
	Actions   map[string]string
}

// Mount 只注册两项迁移操作，候选与公开路由不由此包挂载。
func (s *Service) Mount(m *http.ServeMux) {
	m.HandleFunc("POST "+retrievalPath, platform.Serve(s.retrieve))
	m.HandleFunc("GET "+citationPath, platform.Serve(s.citation))
}

// authenticate 解析 Bearer 与条件必填委托头，并把动作交 Identity 在线验真。
// 委托头允许省略（等效可信绑定由验真结果证明），但重复或空值视为无效凭据。
func (s *Service) authenticate(r *http.Request, op string) (Principal, error) {
	action, ok := s.Actions[op]
	if !ok || action == "" {
		return Principal{}, specconst.Forbidden
	}
	auth := r.Header.Values(specconst.HeaderAuthorization)
	if len(auth) != 1 {
		return Principal{}, specconst.Unauthorized
	}
	parts := strings.Fields(auth[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], specconst.BearerPrefix) || parts[1] == "" {
		return Principal{}, specconst.Unauthorized
	}
	delegation := r.Header.Values(specconst.HeaderDelegation)
	if len(delegation) > 1 || len(delegation) == 1 && delegation[0] == "" {
		return Principal{}, specconst.Unauthorized
	}
	cred := Credentials{Bearer: parts[1], Action: action}
	if len(delegation) == 1 {
		cred.Delegation = delegation[0]
	}
	p, err := s.Auth.Authenticate(r.Context(), cred)
	if err != nil {
		return Principal{}, platform.FaultOf(err)
	}
	if !knowledge.ValidID(p.Tenant) || !knowledge.ValidID(p.Environment) ||
		!knowledge.ValidID(p.Client) || !knowledge.ValidID(p.Subject) ||
		p.Project != "" && !knowledge.ValidID(p.Project) {
		return Principal{}, specconst.Unauthorized
	}
	return p, nil
}

// retrieve 严格解析正文后交给检索用例；不记录查询原文或厂商字段。
func (s *Service) retrieve(w http.ResponseWriter, r *http.Request) error {
	if r.URL.RawQuery != "" {
		return specconst.Invalid
	}
	media, _, err := mime.ParseMediaType(r.Header.Get(specconst.HeaderContentType))
	if err != nil || media != specconst.JSONMediaType {
		return specconst.InvalidFormat
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return specconst.InvalidFormat
	}
	in, err := knowledge.DecodeRetrieval(body)
	platform.LogStep(r.Context(), "request_decode", retrievalOp, err)
	if err != nil {
		return err
	}
	p, err := s.authenticate(r, retrievalOp)
	platform.LogStep(r.Context(), "identity_verify", retrievalOp, err)
	if err != nil {
		return err
	}
	out, err := s.Retrieval.Retrieve(r.Context(), p, in)
	platform.LogStep(r.Context(), "knowledge_retrieve", retrievalOp, err)
	if err != nil {
		return err
	}
	platform.WriteOK(w, out)
	return nil
}

// citation 只读且无请求体，每次按原引用 ID 交给在线复核用例。
func (s *Service) citation(w http.ResponseWriter, r *http.Request) error {
	if r.URL.RawQuery != "" || r.ContentLength > 0 {
		return specconst.Invalid
	}
	id := r.PathValue("citation_id")
	if !knowledge.ValidID(id) {
		return specconst.Invalid
	}
	p, err := s.authenticate(r, citationOp)
	platform.LogStep(r.Context(), "identity_verify", citationOp, err)
	if err != nil {
		return err
	}
	out, err := s.Citations.ReadCitation(r.Context(), p, id)
	platform.LogStep(r.Context(), "citation_read", citationOp, err)
	if err != nil {
		return err
	}
	platform.WriteOK(w, out)
	return nil
}
