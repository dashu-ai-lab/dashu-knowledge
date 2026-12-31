package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	knowledgeapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/knowledge"
	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/authority"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 精确版本摘要与引用坐标；不含查询原文、摘录或凭据。
const chainDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

var chainPrincipal = application.Principal{Tenant: "tenant-01", Environment: "env-01",
	Client: "runtime", Subject: "alice"}

// countingIndex 只记录每组召回次数，不比较异构分值、不重排。
type countingIndex struct {
	calls int
	items []application.Candidate
}

func (i *countingIndex) Search(_ context.Context, _ application.Principal,
	_ application.SearchRequest) ([]application.Candidate, error) {
	i.calls++
	return i.items, nil
}

// chainHandler 按候选坐标回真实权威事实，不合并跨域判权。
func chainHandler(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/internal/v1/knowledge/bindings:resolve":
		chainReply(w, `{"bindings":[{"resource_id":"kb-01","version_id":"ver-01","digest":"`+
			chainDigest+`","group":"group-a"}]}`)
	case "/internal/v1/knowledge/permits:search":
		chainReply(w, `{"allowed":true,"verifiable":true,"documents":["doc-01"],`+
			`"groups":["group-a"],"policy_revision":"policy-01"}`)
	case "/internal/v1/knowledge/citations:project":
		chainReply(w, `{"citation":{"id":"cit-01","document":{"id":"doc-01",`+
			`"version_id":"ver-01","digest":"`+chainDigest+`"},"title":"部署手册","excerpt":"片段",`+
			`"source_ref":"source-01","fragment_ref":"frag-01","position":"1",`+
			`"updated_at":"2026-12-19T12:00:00Z"}}`)
	case "/internal/v1/knowledge/citations:resolve":
		chainReply(w, `{"candidate":{"id":"cit-01","version_id":"ver-01","digest":"`+
			chainDigest+`","group":"group-a","source_ref":"source-01",`+
			`"fragment_ref":"frag-01","dataset_id":"kb-01"}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func chainReply(w http.ResponseWriter, data string) {
	_, _ = w.Write([]byte(`{"code":0,"data":` + data + `}`))
}

// chainService 用真实权威适配器与计数索引装配检索用例，不发 HTTP 回环。
func chainService(t *testing.T, handler http.HandlerFunc) (*knowledgeapp.Service, *countingIndex) {
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	ports, err := authority.NewPorts(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ports.Bindings.Client.HTTP = srv.Client()
	index := &countingIndex{items: []application.Candidate{{
		ID: "cit-01", VersionID: "ver-01", Digest: chainDigest, Group: "group-a",
		SourceRef: "source-01", FragmentRef: "frag-01", DatasetID: "kb-01",
	}}}
	svc, err := knowledgeapp.New(ports.Bindings, ports.Permits, index, ports.Citations)
	if err != nil {
		t.Fatal(err)
	}
	return svc, index
}

// TestProductionRetrieveChain 核对先限权后召回、每组一次与返回前精确复核。
func TestProductionRetrieveChain(t *testing.T) {
	svc, index := chainService(t, chainHandler)
	out, err := svc.Retrieve(context.Background(), chainPrincipal,
		knowledge.RetrievalInput{ResourceIDs: []string{"kb-01"}, Query: "检查目标环境"})
	if err != nil || len(out.Items) != 1 || index.calls != 1 {
		t.Fatalf("生产权威链结果=%+v 召回=%d 错误=%v", out, index.calls, err)
	}
	if out.Items[0].Document.VersionID != "ver-01" || out.Items[0].Document.Digest != chainDigest {
		t.Fatal("返回引用未按精确版本与摘要复核")
	}
}

// TestProductionRetrieveFailureBranches 权威故障整次拒绝、不降级为空且不召回。
func TestProductionRetrieveFailureBranches(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   specconst.Fault
	}{
		{"源 ACL 权威不可用", http.StatusServiceUnavailable, "", specconst.PolicyDown},
		{"权威超时", http.StatusGatewayTimeout, "", specconst.UpstreamTimeout},
		{"上游不符契约", http.StatusBadGateway, "", specconst.BadUpstream},
		{"错版或不可见", http.StatusNotFound, "", specconst.NotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, index := chainService(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			})
			_, err := svc.Retrieve(context.Background(), chainPrincipal,
				knowledge.RetrievalInput{ResourceIDs: []string{"kb-01"}, Query: "检查目标环境"})
			if platform.FaultOf(err) != c.want || index.calls != 0 {
				t.Fatalf("权威故障未整次阻断: err=%v 召回=%d", err, index.calls)
			}
		})
	}
}

// TestProductionReadCitationRevalidates 引用读回每次在线复核，不重召回或换当前版。
func TestProductionReadCitationRevalidates(t *testing.T) {
	svc, index := chainService(t, chainHandler)
	item, err := svc.ReadCitation(context.Background(), chainPrincipal, "cit-01")
	if err != nil || item.ID != "cit-01" || item.Document.VersionID != "ver-01" ||
		index.calls != 0 {
		t.Fatalf("引用读回复核失败: item=%+v 召回=%d err=%v", item, index.calls, err)
	}
	svcHidden, _ := chainService(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	_, err = svcHidden.ReadCitation(context.Background(), chainPrincipal, "cit-01")
	if platform.FaultOf(err) != specconst.NotFound {
		t.Fatalf("撤权或不可见未按 404001 隐藏: %v", err)
	}
}

// resolveAuthorityHandler 按候选坐标给出上下文权威事实，并记录逐类在线验权动作。
func resolveAuthorityHandler(ops *[]string, verified bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/v1/knowledge/authority:verify":
			var in struct {
				Operation string `json:"operation"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			*ops = append(*ops, in.Operation)
			chainReply(w, `{"allowed":true}`)
		case "/internal/v1/knowledge/bindings:verify":
			chainReply(w, `{"verified":`+strconv.FormatBool(verified)+`}`)
		case "/internal/v1/knowledge/policies:current":
			chainReply(w, `{"policy_revision":"policy-prod-01","expires_at":"2027-01-01T00:00:00Z"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

// countingStore 只记录逐类存储读取次数，不产生业务写入或伪造正文。
type countingStore struct{ gloss, mem, writes int }

func (s *countingStore) Within(_ context.Context, _ func(contextapp.Unit) error) error {
	return nil
}

func (s *countingStore) OperationByKey(_ context.Context, _ contextapp.Scope, _, _ string) (
	contextapp.Operation, error) {
	return contextapp.Operation{}, contextapp.ErrNoOperation
}

func (s *countingStore) CurrentGlossary(_ context.Context, _ contextapp.Scope,
	_ string) (contextdomain.GlossaryEntry, error) {
	return contextdomain.GlossaryEntry{}, contextapp.ErrNoOperation
}

func (s *countingStore) ListGlossary(_ context.Context, _ contextapp.Scope,
	_ contextapp.PageQuery) ([]contextdomain.GlossaryEntry, error) {
	s.gloss++
	return []contextdomain.GlossaryEntry{}, nil
}

func (s *countingStore) CurrentMemory(_ context.Context, _ contextapp.Scope,
	_ string) (contextdomain.MemoryEntry, error) {
	return contextdomain.MemoryEntry{}, contextapp.ErrNoOperation
}

func (s *countingStore) ListMemory(_ context.Context, _ contextapp.Scope,
	_ contextapp.PageQuery) ([]contextdomain.MemoryEntry, error) {
	s.mem++
	return []contextdomain.MemoryEntry{}, nil
}

// countingBridge 只记录同进程知识端口调用，不发 HTTP 回环、不返回伪造引用。
type countingBridge struct{ calls int }

func (b *countingBridge) ResolveKnowledge(_ context.Context, _ contextapp.Scope,
	_ []contextdomain.Ref, _ string, _ int) ([]contextdomain.ContextItem, error) {
	b.calls++
	return []contextdomain.ContextItem{}, nil
}

// TestProductionResolveAuthorityChain 用真实权威适配器核对类别启用与逐类限权。
func TestProductionResolveAuthorityChain(t *testing.T) {
	cases := []struct {
		name              string
		enabled, verified bool
		kinds             []string
		want              specconst.Fault
		ops               []string
		gloss, mem, know  int
	}{
		{"仅词库生产权威链", true, true, []string{contextdomain.KindGlossary}, 0,
			[]string{"CONTEXT_RESOLVE", "GLOSSARY_LIST"}, 1, 0, 0},
		{"候选默认关闭", false, true, []string{contextdomain.KindGlossary}, specconst.Forbidden,
			[]string{"CONTEXT_RESOLVE"}, 0, 0, 0},
		{"委托绑定未确证", true, false, []string{contextdomain.KindGlossary}, specconst.Forbidden,
			[]string{"CONTEXT_RESOLVE"}, 0, 0, 0},
		{"混合类别逐类限权", true, true,
			[]string{contextdomain.KindGlossary, contextdomain.KindMemory}, 0,
			[]string{"CONTEXT_RESOLVE", "GLOSSARY_LIST", "MEMORY_LIST"}, 1, 1, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ops := []string{}
			srv := httptest.NewTLSServer(resolveAuthorityHandler(&ops, c.verified))
			t.Cleanup(srv.Close)
			p, err := authority.NewPorts(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			p.Policy.Client.HTTP = srv.Client()
			st, bridge := &countingStore{}, &countingBridge{}
			svc, err := contextapp.New(st, p.Policy)
			if err != nil {
				t.Fatal(err)
			}
			r, err := contextapp.NewResolve(svc, p.Policy, bridge, authority.Enabled(c.enabled))
			if err != nil {
				t.Fatal(err)
			}
			out, err := r.Resolve(context.Background(), scope(), contextdomain.ResolveInput{
				ContextKind: contextdomain.ContextTask, ContextRef: "task-01",
				Kinds: c.kinds, ResourceRefs: []contextdomain.Ref{}, Query: "检查目标环境"})
			got := specconst.Fault(specconst.SuccessCode)
			if err != nil {
				got = platform.FaultOf(err)
			}
			if got != c.want || len(out.Items) != 0 || !reflect.DeepEqual(ops, c.ops) {
				t.Fatalf("解析权威链不符: 码=%d 条目=%d 动作=%v 期望=%v",
					got, len(out.Items), ops, c.ops)
			}
			if st.gloss != c.gloss || st.mem != c.mem || bridge.calls != c.know ||
				st.writes != 0 {
				t.Fatalf("未选类别出现调用或业务写入: 存储=%+v 知识=%d", st, bridge.calls)
			}
			if c.want == 0 && (out.PolicyRevision == "" || out.ExpiresAt == "") {
				t.Fatalf("权威策略修订或最早期限缺证: %+v", out)
			}
		})
	}
}

// maintenanceAuthorityCase 是批准绑定与可信源修订权威的一项反例。
type maintenanceAuthorityCase struct {
	name   string
	path   string
	status int
	body   string
	call   func(*authority.Policy, contextapp.Scope) error
	want   specconst.Fault
}

// approvalCall 与 revisionCall 把候选坐标与最小输入交给真实适配器。
func approvalCall(p *authority.Policy, s contextapp.Scope) error {
	return p.ConsumeApproval(context.Background(), s, "approval-01", "sha256:input")
}

func revisionCall(p *authority.Policy, s contextapp.Scope) error {
	return p.VerifySourceRevision(context.Background(), s, "event-01", "mem-01")
}

// TestProductionMaintenanceAuthority 用真实权威适配器核对批准绑定与源修订反例。
func TestProductionMaintenanceAuthority(t *testing.T) {
	const (
		approvalPath = "/internal/v1/knowledge/approvals:consume"
		revisionPath = "/internal/v1/knowledge/source-revisions:verify"
	)
	cases := []maintenanceAuthorityCase{
		{"批准绑定不匹配", approvalPath, http.StatusBadRequest, "", approvalCall, specconst.Invalid},
		{"批准绑定无权", approvalPath, http.StatusForbidden, "", approvalCall, specconst.Forbidden},
		{"批准消费未知", approvalPath, http.StatusOK, `{"consumed":false}`, approvalCall,
			specconst.PolicyDown},
		{"批准消费确证", approvalPath, http.StatusOK, `{"consumed":true}`, approvalCall, 0},
		{"错修订不确证", revisionPath, http.StatusOK, `{"verified":false}`, revisionCall,
			specconst.Forbidden},
		{"源修订权威不可用", revisionPath, http.StatusServiceUnavailable, "", revisionCall,
			specconst.PolicyDown},
		{"源修订可证", revisionPath, http.StatusOK, `{"verified":true}`, revisionCall, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != c.path {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if c.status != http.StatusOK {
					w.WriteHeader(c.status)
					return
				}
				chainReply(w, c.body)
			}))
			t.Cleanup(srv.Close)
			p, err := authority.NewPorts(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			p.Policy.Client.HTTP = srv.Client()
			got := specconst.Fault(specconst.SuccessCode)
			if err = c.call(p.Policy, scope()); err != nil {
				got = platform.FaultOf(err)
			}
			if got != c.want {
				t.Fatalf("权威反例码=%d 期望=%d", got, c.want)
			}
		})
	}
}

// TestCrossGroupJointAssertions 联合核对目录、装配分面、权威链、三表事务与带码错误。
func TestCrossGroupJointAssertions(t *testing.T) {
	routes, err := os.ReadFile(filepath.Join(repoRoot, "cmd/knowledge/routes.go"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(routes)
	if strings.Count(text, "{http.Method") != 13 ||
		len(redlineIssues("cmd/knowledge/routes.go", text)) != 0 {
		t.Fatal("13 项目录、私有前缀或装配红线不符")
	}
	for _, token := range []string{"func productionPorts", "func isolatedPorts",
		"authority.NewPorts", "authority.FailClosed", "contextstore.NewAdapter"} {
		if !strings.Contains(text, token) {
			t.Fatalf("装配分面未登记: %s", token)
		}
	}
	for id, status := range platform.Gates() {
		if status != platform.GatePending {
			t.Fatalf("门禁被提级: %s=%s", id, status)
		}
	}
	if len(platform.CandidateRoutes()) != 0 || len(authority.Enabled(false)) != 0 ||
		len(authority.Enabled(true)) != 3 {
		t.Fatal("候选开关或类别启用集合不符")
	}
	ctx := context.Background()
	svc, index := chainService(t, chainHandler)
	retrieved, err := svc.Retrieve(ctx, chainPrincipal,
		knowledge.RetrievalInput{ResourceIDs: []string{"kb-01"}, Query: "检查目标环境"})
	if err != nil || len(retrieved.Items) != 1 || index.calls != 1 {
		t.Fatalf("检索权威链组合回归: %+v/%d/%v", retrieved, index.calls, err)
	}
	item, err := svc.ReadCitation(ctx, chainPrincipal, "cit-01")
	if err != nil || item.Document.VersionID != "ver-01" {
		t.Fatalf("引用复核组合回归: %+v/%v", item, err)
	}
	ops := []string{}
	srv := httptest.NewTLSServer(resolveAuthorityHandler(&ops, true))
	t.Cleanup(srv.Close)
	p, err := authority.NewPorts(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	p.Policy.Client.HTTP = srv.Client()
	st, bridge := &countingStore{}, &countingBridge{}
	cs, err := contextapp.New(st, p.Policy)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := contextapp.NewResolve(cs, p.Policy, bridge, authority.Enabled(true))
	if err != nil {
		t.Fatal(err)
	}
	cand, err := rs.Resolve(ctx, scope(), contextdomain.ResolveInput{
		ContextKind: contextdomain.ContextTask, ContextRef: "task-01",
		Kinds:        []string{contextdomain.KindGlossary},
		ResourceRefs: []contextdomain.Ref{}, Query: "检查目标环境"})
	if err != nil || cand.PolicyRevision == "" || cand.ExpiresAt == "" ||
		len(cand.Items) != 0 || st.writes != 0 || bridge.calls != 0 {
		t.Fatalf("解析权威链组合回归: %+v/%+v/%d/%v", cand, st, bridge.calls, err)
	}
	tx := &transactionStore{ops: map[string]contextapp.Operation{}}
	ts, err := contextapp.New(tx, &testAuthority{})
	if err != nil {
		t.Fatal(err)
	}
	entry, tag := txCreate(t, ts)
	if _, got, err := ts.GetGlossary(ctx, txScope, entry); err != nil || got != tag {
		t.Fatalf("三表事务回读组合回归: %s/%v", got, err)
	}
	w := httptest.NewRecorder()
	platform.WriteFault(w, specconst.PolicyDown)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "503002") ||
		strings.Contains(w.Body.String(), "403001") {
		t.Fatalf("带码错误组合回归: %d %s", w.Code, w.Body)
	}
}
