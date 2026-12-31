package contextaccess

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/authority"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// fakeAuth 通过构造函数注入，不使用运行时打桩或演示凭据回退。
type fakeAuth struct{}

func (fakeAuth) Authenticate(_ context.Context, c application.Credentials) (application.Principal, error) {
	if c.Action == "" || c.Bearer == "" {
		return application.Principal{}, specconst.Unauthorized
	}
	return application.Principal{Tenant: "tenant", Environment: "test",
		Client: "context", Subject: "alice"}, nil
}

func testService() *Service {
	return &Service{Auth: fakeAuth{}, Materials: authority.FailClosed{},
		Actions: map[string]string{opMaterials: "context.materials.read",
			opResolve: "context.resolve", opGlossaryCreate: "context.glossary.create"}}
}

func call(t *testing.T, m *http.ServeMux, method, path, body string,
	headers map[string]string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(specconst.HeaderRequestID, "test-context")
	r.Header.Set(specconst.HeaderAuthorization, "Bearer token-01")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	var env envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("信封解析失败: %s", w.Body)
	}
	return w, env
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// TestMaterialsFailsExplicitly 交接候选只给事实或显式 503003，不投影空页。
func TestMaterialsFailsExplicitly(t *testing.T) {
	m := http.NewServeMux()
	testService().MountMaterials(m)
	w, env := call(t, m, http.MethodGet, materialsPath, "", nil)
	if w.Code != 503 || env.Code != int(specconst.DependencyDown) ||
		string(env.Data) != "null" || strings.Contains(string(env.Data), "items") {
		t.Fatalf("依赖不可证未显式报错: %d %s", w.Code, w.Body)
	}
	notMounted := http.NewServeMux()
	if _, pattern := notMounted.Handler(httptest.NewRequest(http.MethodGet, materialsPath, nil)); pattern != "" {
		t.Fatal("未开启时交接候选被注册")
	}
}

// TestResolveRejectsWriteHeaders 只读解析不接受幂等键或条件头。
func TestResolveRejectsWriteHeaders(t *testing.T) {
	m := http.NewServeMux()
	testService().MountContext(m)
	body := `{"context_kind":"TASK","context_ref":"task-01","kinds":["GLOSSARY"],` +
		`"resource_refs":[],"query":"部署手册"}`
	for _, header := range []string{specconst.HeaderIdempotency, specconst.HeaderIfMatch} {
		t.Run(header, func(t *testing.T) {
			w, env := call(t, m, http.MethodPost, resolvePath, body,
				map[string]string{specconst.HeaderContentType: specconst.JSONMediaType, header: "x"})
			if w.Code != 400 || env.Code != int(specconst.Invalid) {
				t.Fatalf("只读命令未拒绝写头: %d %s", w.Code, w.Body)
			}
		})
	}
}

// TestCreateRequiresIdempotencyKey 写命令缺原键按 400002 拒绝，不进入用例。
func TestCreateRequiresIdempotencyKey(t *testing.T) {
	m := http.NewServeMux()
	testService().MountContext(m)
	body := `{"scope_kind":"PERSONAL","scope_ref":"alice","language":"zh-CN","term":"部署",` +
		`"definition":"部署说明","source_ref":{"id":"source-01","version_id":"ver-01",` +
		`"digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}`
	w, env := call(t, m, http.MethodPost, glossaryPath, body,
		map[string]string{specconst.HeaderContentType: specconst.JSONMediaType})
	if w.Code != 400 || env.Code != int(specconst.Missing) {
		t.Fatalf("缺原键未拒绝: %d %s", w.Code, w.Body)
	}
}

// TestRequestBodyLimit 64 KiB 请求体上限显式报错，不静默截断必需材料。
func TestRequestBodyLimit(t *testing.T) {
	m := http.NewServeMux()
	testService().MountContext(m)
	body := `{"query":"` + strings.Repeat("a", specconst.MaxRequestBody) + `"}`
	w, env := call(t, m, http.MethodPost, resolvePath, body,
		map[string]string{specconst.HeaderContentType: specconst.JSONMediaType})
	if w.Code != 400 || env.Code != int(specconst.InvalidFormat) {
		t.Fatalf("超限请求未按格式错误拒绝: %d %s", w.Code, w.Body)
	}
}
