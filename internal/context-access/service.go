// Package contextaccess 是上下文候选与交接候选的 HTTP 入口适配层。
// 本包只解析协议形状、验真与映射错误，不实现业务规则或直接操作数据库。
package contextaccess

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 10 项上下文候选加 1 项交接候选；两项知识访问迁移路由不在此包注册。
const (
	resolvePath       = "/internal/v1/contexts/resolve"
	glossaryPath      = "/internal/v1/glossary-entries"
	glossaryEntryPath = "/internal/v1/glossary-entries/{entry_id}"
	memoryPath        = "/internal/v1/memory-entries"
	memoryEntryPath   = "/internal/v1/memory-entries/{entry_id}"
	correctionsPath   = "/internal/v1/memory-entries/{entry_id}/corrections"
	invalidationsPath = "/internal/v1/memory-entries/{entry_id}/invalidations"
	materialsPath     = "/internal/v1/task-materials"
)

// 逐操作标识用于查动作白名单，未登记即拒绝。
const (
	opResolve        = "resolveContext"
	opGlossaryList   = "listGlossaryEntries"
	opGlossaryCreate = "createGlossaryEntry"
	opGlossaryGet    = "readGlossaryEntry"
	opGlossaryPatch  = "updateGlossaryEntry"
	opMemoryCreate   = "createMemoryEntry"
	opMemoryList     = "listMemoryEntries"
	opMemoryGet      = "readMemoryEntry"
	opMemoryCorrect  = "correctMemoryEntry"
	opMemoryInvalid  = "invalidateMemoryEntry"
	opMaterials      = "readTaskMaterials"
)

// MaterialFacts 只提供本域可证材料事实，失败必须显式报错。
type MaterialFacts interface {
	Facts(context.Context, contextapp.Scope) (any, error)
}

// Service 组合入口所需端口；Actions 是逐操作动作白名单。
type Service struct {
	Auth      application.Authenticator
	App       *contextapp.Service
	Resolve   *contextapp.ResolveService
	Materials MaterialFacts
	Actions   map[string]string
}

// MountContext 注册 10 项上下文候选，仅在配置显式开启时调用。
func (s *Service) MountContext(m *http.ServeMux) {
	m.HandleFunc("POST "+resolvePath, platform.Serve(s.resolve))
	m.HandleFunc("GET "+glossaryPath, platform.Serve(s.listGlossary))
	m.HandleFunc("POST "+glossaryPath, platform.Serve(s.createGlossary))
	m.HandleFunc("GET "+glossaryEntryPath, platform.Serve(s.getGlossary))
	m.HandleFunc("PATCH "+glossaryEntryPath, platform.Serve(s.patchGlossary))
	m.HandleFunc("POST "+memoryPath, platform.Serve(s.createMemory))
	m.HandleFunc("GET "+memoryPath, platform.Serve(s.listMemory))
	m.HandleFunc("GET "+memoryEntryPath, platform.Serve(s.getMemory))
	m.HandleFunc("POST "+correctionsPath, platform.Serve(s.correctMemory))
	m.HandleFunc("POST "+invalidationsPath, platform.Serve(s.invalidateMemory))
}

// MountMaterials 注册交接候选，未开启时不注册且不得由 BFF 替代。
func (s *Service) MountMaterials(m *http.ServeMux) {
	m.HandleFunc("GET "+materialsPath, platform.Serve(s.materials))
}

// authenticate 逐操作在线验真，主体与环境只取认证结果。
func (s *Service) authenticate(r *http.Request, op string) (contextapp.Scope, error) {
	action, ok := s.Actions[op]
	if !ok || action == "" {
		return contextapp.Scope{}, specconst.Forbidden
	}
	auth := r.Header.Values(specconst.HeaderAuthorization)
	if len(auth) != 1 {
		return contextapp.Scope{}, specconst.Unauthorized
	}
	parts := strings.Fields(auth[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], specconst.BearerPrefix) {
		return contextapp.Scope{}, specconst.Unauthorized
	}
	delegation := r.Header.Values(specconst.HeaderDelegation)
	if len(delegation) > 1 {
		return contextapp.Scope{}, specconst.Unauthorized
	}
	cred := application.Credentials{Bearer: parts[1], Action: action}
	if len(delegation) == 1 {
		cred.Delegation = delegation[0]
	}
	p, err := s.Auth.Authenticate(r.Context(), cred)
	if err != nil {
		return contextapp.Scope{}, platform.FaultOf(err)
	}
	return contextapp.Scope{Environment: p.Environment, Tenant: p.Tenant,
		Actor: p.Subject, Project: p.Project}, nil
}

// decode 严格解析 JSON 请求体并返回原始字节，供原输入摘要查证。
func decode(r *http.Request, target any) ([]byte, error) {
	media, _, err := mime.ParseMediaType(r.Header.Get(specconst.HeaderContentType))
	if err != nil || media != specconst.JSONMediaType {
		return nil, specconst.InvalidFormat
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, specconst.InvalidFormat
	}
	if err = platform.DecodeStrict(body, target); err != nil {
		return nil, err
	}
	return body, nil
}

// command 组装写命令前置条件，原键与强标签由领域规则校验。
func command(r *http.Request, op, entry string, body []byte, match, memory bool) (
	contextapp.Command, error) {
	cmd := contextapp.Command{Op: op, EntryID: entry, Digest: contextapp.DigestOf(body),
		NeedsIfMatch: match, Memory: memory}
	key, err := contextdomain.IdempotencyKey(r.Header.Get(specconst.HeaderIdempotency))
	if err != nil {
		return cmd, err
	}
	cmd.Key = key
	if match {
		cmd.IfMatch = r.Header.Get(specconst.HeaderIfMatch)
	}
	return cmd, nil
}

// writeResult 恢复原 201/200 回执并带强 ETag，不改写业务正文。
func writeResult(w http.ResponseWriter, out contextapp.Result) {
	data := json.RawMessage(out.Receipt)
	tag := platform.StrongETag(out.ETag)
	if out.Created {
		platform.WriteCreated(w, out.Location, tag, data)
		return
	}
	platform.WriteOKETag(w, tag, data)
}

// pageQuery 从查询串提取已校验形状；具体范围合法性由领域与权威复核。
func pageQuery(r *http.Request) (contextapp.PageQuery, error) {
	q := r.URL.Query()
	out := contextapp.PageQuery{Kind: q.Get("scope_kind"), Ref: q.Get("scope_ref"),
		Language: q.Get("language"), Query: q.Get("q"), Cursor: q.Get("cursor"),
		Limit: specconst.DefaultPageLimit}
	if out.Kind == "" || out.Ref == "" {
		return out, specconst.Missing
	}
	if err := contextdomain.ValidateScope(contextdomain.ScopeKind(out.Kind), out.Ref); err != nil {
		return out, err
	}
	return out, nil
}
