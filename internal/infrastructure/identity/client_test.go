package identity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

const okPrincipal = `{"tenant_id":"tenant","environment":"test","client":"bff",` +
	`"subject":"alice","employee_delegated":true}`

func TestAuthenticate(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		cred       application.Credentials
		want       error
		wantAction string
	}{
		{"可信委托成功", 200, okPrincipal,
			application.Credentials{Bearer: "t1", Delegation: "d1", Action: "knowledge.retrieve"}, nil, "knowledge.retrieve"},
		{"等效绑定可省委托", 200, `{"tenant_id":"tenant","environment":"test","client":"bff",` +
			`"subject":"alice","requires_employee":true,"equivalent_binding":true}`,
			application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"}, nil, "knowledge.retrieve"},
		{"缺委托且需员工", 200, `{"tenant_id":"tenant","environment":"test","client":"bff",` +
			`"subject":"alice","requires_employee":true}`,
			application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"}, specconst.Forbidden, ""},
		{"确证过期", 200, `{"expired":true}`,
			application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"}, specconst.Expired, ""},
		{"受众或凭据不符", 401, `internal audience mismatch`,
			application.Credentials{Bearer: "bad", Action: "knowledge.retrieve"}, specconst.Unauthorized, ""},
		{"动作未授权", 403, `internal action denied`,
			application.Credentials{Bearer: "t1", Action: "unknown"}, specconst.Forbidden, ""},
		{"上游不符契约", 502, `bad gateway`,
			application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"}, specconst.BadUpstream, ""},
		{"身份权威不可用", 500, `identity down`,
			application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"}, specconst.PolicyDown, ""},
		{"上游超时状态", 504, `upstream timeout`,
			application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"}, specconst.UpstreamTimeout, ""},
		{"响应结构非法", 200, `{not-json`,
			application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"}, specconst.BadUpstream, ""},
		{"空动作直接拒绝", 200, okPrincipal,
			application.Credentials{Bearer: "t1"}, specconst.Unauthorized, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got verifyRequest
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&got)
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			client, err := New(srv.URL, "dashu-knowledge-host")
			if err != nil {
				t.Fatal(err)
			}
			client.HTTP = srv.Client()
			p, err := client.Authenticate(context.Background(), c.cred)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want != nil && strings.Contains(err.Error(), c.body) {
				t.Fatal("上游原文被外传")
			}
			if c.wantAction != "" && (got.Action != c.wantAction ||
				got.Audience != "dashu-knowledge-host" || got.Bearer != c.cred.Bearer) {
				t.Fatalf("验真输入不符: %+v", got)
			}
			if c.want == nil && (p.Subject != "alice" || p.Tenant != "tenant") {
				t.Fatalf("可信主体未取认证结果: %+v", p)
			}
		})
	}
}

func TestIdentityUnavailable(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	client, err := New(srv.URL, "dashu-knowledge-host")
	if err != nil {
		t.Fatal(err)
	}
	client.HTTP = srv.Client()
	srv.Close()
	_, err = client.Authenticate(context.Background(),
		application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"})
	if err != specconst.PolicyDown {
		t.Fatalf("身份权威不可用应失败关闭: %v", err)
	}
}

// TestOutboundTimeout 出站等待超时按 504001 映射，不冒充身份权威不可用。
func TestOutboundTimeout(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write([]byte(okPrincipal))
	}))
	defer srv.Close()
	client, err := New(srv.URL, "dashu-knowledge-host")
	if err != nil {
		t.Fatal(err)
	}
	c := srv.Client()
	c.Timeout = 5 * time.Millisecond
	client.HTTP = c
	_, err = client.Authenticate(context.Background(),
		application.Credentials{Bearer: "t1", Action: "knowledge.retrieve"})
	if err != specconst.UpstreamTimeout {
		t.Fatalf("出站超时映射错误: %v", err)
	}
}

func TestNewRejectsUnregisteredConfig(t *testing.T) {
	cases := []struct{ base, audience string }{
		{"", "host"}, {"http://insecure.invalid", "host"}, {"https://ok.invalid", ""},
	}
	for _, c := range cases {
		t.Run(c.base+c.audience, func(t *testing.T) {
			if _, err := New(c.base, c.audience); err == nil {
				t.Fatal("未登记配置不得构造适配器")
			}
		})
	}
}
