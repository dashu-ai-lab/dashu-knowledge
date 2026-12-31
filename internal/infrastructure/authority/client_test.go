package authority

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 权威侧正反样本的精确摘要与 UTC 时间，不携带正文、令牌或凭据。
const (
	testDigest  = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testUpdated = "2026-12-31T00:00:00Z"
	testExpires = "2027-01-01T00:00:00Z"
)

var (
	testPrincipal = application.Principal{Tenant: "tenant-01", Environment: "env-01",
		Client: "runtime", Subject: "alice"}
	testScope = contextapp.Scope{Environment: "env-01", Tenant: "tenant-01", Actor: "alice"}
)

// testPorts 用 TLS 隔离桩提供可注入坐标，生产代码不依赖桩证书。
func testPorts(t *testing.T, handler http.HandlerFunc) *Ports {
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	p, err := NewPorts(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	p.Bindings.Client.HTTP = srv.Client()
	return p
}

// replyOf 只回三字段信封，data 为已登记的候选坐标最小事实。
func replyOf(w http.ResponseWriter, data string) {
	_, _ = w.Write([]byte(`{"code":0,"data":` + data + `}`))
}

// successHandler 按候选坐标分别回一类权威事实，不跨域合并判权。
func successHandler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case pathBindings:
		replyOf(w, `{"bindings":[{"resource_id":"res-01","version_id":"ver-01","digest":"`+
			testDigest+`","group":"group-01"}]}`)
	case pathPermits:
		replyOf(w, `{"allowed":true,"verifiable":true,"documents":["doc-01"],`+
			`"groups":["group-01"],"policy_revision":"rev-01"}`)
	case pathProject:
		replyOf(w, `{"citation":{"id":"cit-01","document":{"id":"doc-01",`+
			`"version_id":"ver-01","digest":"`+testDigest+`"},"title":"标题","excerpt":"片段",`+
			`"source_ref":"src-01","fragment_ref":"frag-01","position":"1","updated_at":"`+
			testUpdated+`"}}`)
	case pathCitation:
		replyOf(w, `{"candidate":{"id":"cit-01","version_id":"ver-01","digest":"`+
			testDigest+`","group":"group-01","source_ref":"src-01",`+
			`"fragment_ref":"frag-01","dataset_id":"res-01"}}`)
	case pathPolicy:
		replyOf(w, `{"policy_revision":"rev-01","expires_at":"`+testExpires+`"}`)
	case pathFacts:
		replyOf(w, `{"items":[{"ref":"ref-01","kind":"GLOSSARY","digest":"`+testDigest+`"}]}`)
	case pathApproval:
		replyOf(w, `{"consumed":true}`)
	case pathVerify:
		replyOf(w, `{"allowed":true}`)
	case pathSourceRevision, pathBindingVerify:
		replyOf(w, `{"verified":true}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// TestPortsCarryTrustedFacts 核对各窄端口只回可证事实且不伪造空成功。
func TestPortsCarryTrustedFacts(t *testing.T) {
	p := testPorts(t, successHandler)
	ctx := context.Background()
	candidate := application.Candidate{ID: "cit-01", VersionID: "ver-01",
		Digest: testDigest, Group: "group-01", SourceRef: "src-01",
		FragmentRef: "frag-01", DatasetID: "res-01"}
	cases := []struct {
		name string
		call func() error
	}{
		{"可信绑定", func() error {
			out, err := p.Bindings.Expected(ctx, testPrincipal, []string{"res-01"})
			if err == nil && (len(out) != 1 || out[0].VersionID != "ver-01") {
				t.Fatal("绑定事实不完整")
			}
			return err
		}},
		{"源 ACL 裁决", func() error {
			out, err := p.Permits.PermitSearch(ctx, testPrincipal, nil)
			if err == nil && (out.PolicyRevision == "" || len(out.Groups) != 1) {
				t.Fatal("裁决事实不完整")
			}
			return err
		}},
		{"精确引用投影", func() error {
			out, err := p.Citations.Project(ctx, testPrincipal, candidate)
			if err == nil && (out.ID != "cit-01" || out.Document.Digest != testDigest) {
				t.Fatal("引用与候选精确版本不一致")
			}
			return err
		}},
		{"引用解析", func() error {
			out, err := p.Citations.Resolve(ctx, testPrincipal, "cit-01")
			if err == nil && (out.VersionID != "ver-01" || out.DatasetID != "res-01") {
				t.Fatal("引用解析缺精确版本")
			}
			return err
		}},
		{"当前策略", func() error {
			revision, expires, err := p.Policy.CurrentPolicy(ctx, testScope)
			if err == nil && (revision == "" || expires != testExpires) {
				t.Fatal("策略修订或时效缺失")
			}
			return err
		}},
		{"在线验权", func() error { return p.Policy.Verify(ctx, testScope, "CONTEXT_RESOLVE") }},
		{"批准消费", func() error { return p.Policy.ConsumeApproval(ctx, testScope, "appr-01", "dg-01") }},
		{"源修订", func() error { return p.Policy.VerifySourceRevision(ctx, testScope, "ev-01", "rev-01") }},
		{"委托绑定", func() error { return p.Policy.VerifyBinding(ctx, testScope, "TASK", "ctx-01", "") }},
		{"材料事实", func() error {
			out, err := p.Materials.Facts(ctx, testScope)
			if err == nil && out == nil {
				t.Fatal("交接分支返回了空成功")
			}
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.call(); err != nil {
				t.Fatalf("权威事实未按预期返回: %v", err)
			}
		})
	}
}

// TestPortsFailClosedOnAuthorityFaults 断言上游故障只回已登记依赖错误。
func TestPortsFailClosedOnAuthorityFaults(t *testing.T) {
	bindings := func(p *Ports) error {
		_, err := p.Bindings.Expected(context.Background(), testPrincipal, []string{"res-01"})
		return err
	}
	cases := []struct {
		name    string
		handler http.HandlerFunc
		call    func(*Ports) error
		want    specconst.Fault
	}{
		{"权威不可用", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}, bindings, specconst.PolicyDown},
		{"上游不符契约", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"code":0,"data":`))
		}, bindings, specconst.BadUpstream},
		{"缺 data", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"code":0}`))
		}, bindings, specconst.BadUpstream},
		{"重复键", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"code":0,"data":{"bindings":[],"bindings":[]}}`))
		}, bindings, specconst.BadUpstream},
		{"空材料事实", func(w http.ResponseWriter, _ *http.Request) {
			replyOf(w, `{"items":[]}`)
		}, func(p *Ports) error {
			_, err := p.Materials.Facts(context.Background(), testScope)
			return err
		}, specconst.DependencyDown},
		{"缺策略修订", func(w http.ResponseWriter, _ *http.Request) {
			replyOf(w, `{"expires_at":"`+testExpires+`"}`)
		}, func(p *Ports) error {
			_, _, err := p.Policy.CurrentPolicy(context.Background(), testScope)
			return err
		}, specconst.PolicyDown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := testPorts(t, c.handler)
			err := c.call(p)
			if err == nil {
				t.Fatal("故障不得返回空集合或成功")
			}
			got := platform.FaultOf(err)
			if got.Status() < http.StatusInternalServerError {
				t.Fatalf("故障被降级为业务错误: %v", got)
			}
			if !strings.Contains(err.Error(), got.Message()) || !strings.Contains(got.Error(), " ") {
				t.Fatalf("异常未同时带错误码与描述: %v", err)
			}
			if got != c.want {
				t.Fatalf("错误码不符: got=%v want=%v", got, c.want)
			}
		})
	}
}

// TestConcurrentAuthorityFacts 覆盖并发装配路径，由 go test -race 复核。
func TestConcurrentAuthorityFacts(t *testing.T) {
	p := testPorts(t, successHandler)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = p.Bindings.Expected(context.Background(), testPrincipal, []string{"res-01"})
			_, _ = p.Materials.Facts(context.Background(), testScope)
		}()
	}
	wg.Wait()
}
