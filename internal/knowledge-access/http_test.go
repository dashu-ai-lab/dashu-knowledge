package knowledgeaccess

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// fakePorts 通过构造函数注入，替代 Identity、检索与源权威，不使用运行时打桩。
type fakePorts struct {
	revoked     bool
	err         error
	searches    int
	citations   int
	lastSubject string
}

func (f *fakePorts) Authenticate(_ context.Context, c Credentials) (Principal, error) {
	if c.Action == "" {
		return Principal{}, specconst.Forbidden
	}
	switch c.Bearer {
	case "alice", "bob":
		if c.Delegation != c.Bearer+"-verified" {
			return Principal{}, specconst.Unauthorized
		}
		return Principal{Tenant: "tenant", Environment: "test", Client: "harness",
			Subject: c.Bearer, EmployeeDelegated: true}, nil
	case "service":
		return Principal{Tenant: "tenant", Environment: "test", Client: "bff",
			Subject: "application"}, nil
	case "expired":
		return Principal{}, specconst.Expired
	case "policy-down":
		return Principal{}, specconst.PolicyDown
	default:
		return Principal{}, specconst.Unauthorized
	}
}

func (f *fakePorts) Retrieve(_ context.Context, p Principal,
	in knowledge.RetrievalInput) (knowledge.CitationList, error) {
	f.searches++
	f.lastSubject = p.Subject
	if f.err != nil {
		return knowledge.CitationList{}, f.err
	}
	out := knowledge.CitationList{Items: []knowledge.Citation{citation("cit-01")}}
	if p.Subject == "alice" && in.EffectiveLimit() > 1 {
		out.Items = append(out.Items, citation("cit-02"))
	}
	return out, nil
}

func (f *fakePorts) ReadCitation(_ context.Context, p Principal, id string) (knowledge.Citation, error) {
	f.citations++
	if f.err != nil {
		return knowledge.Citation{}, f.err
	}
	if id == "cit-02" && (f.revoked || p.Subject != "alice") {
		return knowledge.Citation{}, specconst.NotFound
	}
	if id != "cit-01" && id != "cit-02" {
		return knowledge.Citation{}, specconst.NotFound
	}
	return citation(id), nil
}

func citation(id string) knowledge.Citation {
	return knowledge.Citation{
		ID: id, Document: knowledge.DocumentVersion{
			ID: "doc-01", VersionID: "ver-01",
			Digest: specconst.DigestPrefix + strings.Repeat("a", 64),
		},
		Title: "部署手册", Excerpt: "检查目标环境", SourceRef: "source-01",
		FragmentRef: "frag-01", Position: "第1节", UpdatedAt: "2026-12-19T12:00:00Z",
	}
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func call(t *testing.T, m http.Handler, method, path, token, body string, status int, code int) envelope {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(specconst.HeaderRequestID, "test-knowledge")
	r.Header.Set(specconst.HeaderAuthorization, specconst.BearerPrefix+" "+token)
	if token == "alice" || token == "bob" {
		r.Header.Set(specconst.HeaderDelegation, token+"-verified")
	}
	if body != "" {
		r.Header.Set(specconst.HeaderContentType, specconst.JSONMediaType)
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	var env envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("信封解析失败: %s", w.Body)
	}
	if w.Code != status || env.Code != code ||
		w.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore ||
		w.Header().Get(specconst.HeaderRequestID) != "test-knowledge" {
		t.Fatalf("期望 %d/%d，实际 %d %s", status, code, w.Code, w.Body)
	}
	if code != 0 && (string(env.Data) != "null" || env.Message == "") {
		t.Fatalf("失败信封必须 data:null: %s", w.Body)
	}
	return env
}

func setup(t *testing.T) (*http.ServeMux, *fakePorts) {
	t.Helper()
	f := &fakePorts{}
	s := &Service{Auth: f, Retrieval: f, Citations: f, Actions: map[string]string{
		retrievalOp: "knowledge.retrieve", citationOp: "knowledge.citation.read",
	}}
	m := http.NewServeMux()
	s.Mount(m)
	return m, f
}

const query = `{"resource_ids":["kb-01"],"query":"部署手册"}`

func TestSearchAuthorizesPerUserAndVersion(t *testing.T) {
	m, f := setup(t)
	alice := call(t, m, http.MethodPost, retrievalPath, "alice", query, 200, 0)
	bob := call(t, m, http.MethodPost, retrievalPath, "bob", query, 200, 0)
	var a, b knowledge.CitationList
	if json.Unmarshal(alice.Data, &a) != nil || json.Unmarshal(bob.Data, &b) != nil ||
		len(a.Items) != 2 || len(b.Items) != 1 || a.NextCursor != nil || b.NextCursor != nil {
		t.Fatalf("按主体授权的结果不符: %s / %s", alice.Data, bob.Data)
	}
	if f.searches != 2 || f.lastSubject != "bob" {
		t.Fatalf("检索次数或主体不符: %+v", f)
	}
}

func TestCitationReauthorizesAndHidesOldContent(t *testing.T) {
	m, f := setup(t)
	path := "/internal/v1/knowledge/citations/cit-02"
	call(t, m, http.MethodGet, path, "alice", "", 200, 0)
	call(t, m, http.MethodGet, path, "bob", "", 404, int(specconst.NotFound))
	f.revoked = true
	call(t, m, http.MethodGet, path, "alice", "", 404, int(specconst.NotFound))
	f.err = specconst.PolicyDown
	before := f.searches
	call(t, m, http.MethodPost, retrievalPath, "alice", query, 503, int(specconst.PolicyDown))
	if f.searches != before+1 {
		t.Fatal("授权依赖故障仍发起了多次召回")
	}
}

func TestValidationDependenciesAndLegacyFields(t *testing.T) {
	m, f := setup(t)
	cases := []struct {
		name, body string
		code       int
	}{
		{"缺少必填", `{"query":"q"}`, int(specconst.Missing)},
		{"重复资源", `{"resource_ids":["kb-01","kb-01"],"query":"q"}`, int(specconst.Invalid)},
		{"limit 越界", `{"resource_ids":["kb-01"],"query":"q","limit":51}`, int(specconst.Invalid)},
		{"旧 knowledge_base_refs", `{"knowledge_base_refs":["kb-01"],"query":"q"}`, int(specconst.InvalidFormat)},
		{"旧 top_k", `{"resource_ids":["kb-01"],"query":"q","top_k":2}`, int(specconst.InvalidFormat)},
		{"厂商密钥字段", `{"resource_ids":["kb-01"],"query":"q","api_key":"secret"}`, int(specconst.InvalidFormat)},
		{"重复键", `{"resource_ids":["kb-01"],"resource_ids":["kb-02"],"query":"q"}`, int(specconst.InvalidFormat)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			call(t, m, http.MethodPost, retrievalPath, "alice", c.body, 400, c.code)
		})
	}
	if f.searches != 0 {
		t.Fatal("非法请求到达了检索用例")
	}
	call(t, m, http.MethodPost, retrievalPath, "expired", query, 401, int(specconst.Expired))
	call(t, m, http.MethodPost, retrievalPath, "policy-down", query, 503, int(specconst.PolicyDown))
	call(t, m, http.MethodGet, "/internal/v1/knowledge/citations/missing", "alice", "", 404,
		int(specconst.NotFound))
}

func TestDelegationAndActionBoundary(t *testing.T) {
	m, f := setup(t)
	r := httptest.NewRequest(http.MethodPost, retrievalPath, strings.NewReader(query))
	r.Header.Set(specconst.HeaderContentType, specconst.JSONMediaType)
	r.Header.Set(specconst.HeaderAuthorization, "Bearer alice")
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != 401 || f.searches != 0 {
		t.Fatalf("缺委托应拒绝且不发起检索: %d %s", w.Code, w.Body)
	}
	noAction := &Service{Auth: f, Retrieval: f, Citations: f, Actions: map[string]string{}}
	m2 := http.NewServeMux()
	noAction.Mount(m2)
	call(t, m2, http.MethodPost, retrievalPath, "service", query, 403, int(specconst.Forbidden))
	if f.searches != 0 {
		t.Fatal("未登记动作仍发起了检索")
	}
}

func TestEnvelopeStatusEquation(t *testing.T) {
	m, _ := setup(t)
	cases := []struct {
		token string
		code  int
	}{
		{"expired", int(specconst.Expired)}, {"policy-down", int(specconst.PolicyDown)},
	}
	for _, c := range cases {
		t.Run(fmt.Sprint(c.code), func(t *testing.T) {
			call(t, m, http.MethodPost, retrievalPath, c.token, query, c.code/1000, c.code)
		})
	}
}
