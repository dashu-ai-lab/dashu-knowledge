package contextapp

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 权威策略修订与最早期限的测试常量，非法或空值代表期限不可证。
const (
	testPolicyRevision = "policy-01"
	testPolicyExpires  = "2027-01-01T00:00:00Z"
)

// fakeBinding 记录委托绑定核验与策略读取，不产生任何业务写入。
type fakeBinding struct {
	bindingErr, policyErr error
	expires               string
	bindings, policies    int
}

func (f *fakeBinding) VerifyBinding(_ context.Context, _ Scope, _, _, _ string) error {
	f.bindings++
	return f.bindingErr
}

func (f *fakeBinding) CurrentPolicy(_ context.Context, _ Scope) (string, string, error) {
	f.policies++
	return testPolicyRevision, f.expires, f.policyErr
}

// fakeKnowledge 只记录同进程端口调用，不发起任何 HTTP 回环。
type fakeKnowledge struct {
	err   error
	calls int
	wrong bool
	items []contextdomain.ContextItem
}

func (f *fakeKnowledge) ResolveKnowledge(_ context.Context, _ Scope,
	refs []contextdomain.Ref, _ string, _ int) ([]contextdomain.ContextItem, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if f.wrong {
		return nil, specconst.NotFound
	}
	_ = refs
	return f.items, nil
}

func resolveInput() contextdomain.ResolveInput {
	return contextdomain.ResolveInput{ContextKind: contextdomain.ContextTask,
		ContextRef: "task-01", Kinds: []string{contextdomain.KindGlossary},
		ResourceRefs: []contextdomain.Ref{}, Query: "部署手册"}
}

func newResolve() (*ResolveService, *fakeStore, *fakeBinding, *fakeKnowledge) {
	svc, st, _ := newFakes()
	binding, knowledgePort := &fakeBinding{expires: testPolicyExpires}, &fakeKnowledge{}
	r, err := NewResolve(svc, binding, knowledgePort, map[string]bool{
		contextdomain.KindGlossary: true, contextdomain.KindMemory: true,
		contextdomain.KindKnowledge: true,
	})
	if err != nil {
		panic(err)
	}
	return r, st, binding, knowledgePort
}

// TestResolveValidation 覆盖非法类别、未启用类别、缺引用与合法空命中。
func TestResolveValidation(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*contextdomain.ResolveInput, *ResolveService)
		want    error
		glossRd int
	}{
		{"合法空命中", func(*contextdomain.ResolveInput, *ResolveService) {}, nil, 1},
		{"非法类别", func(in *contextdomain.ResolveInput, _ *ResolveService) {
			in.Kinds = []string{"UNKNOWN"}
		}, specconst.Invalid, 0},
		{"缺 resource_refs", func(in *contextdomain.ResolveInput, _ *ResolveService) {
			in.ResourceRefs = nil
		}, specconst.Missing, 0},
		{"未启用类别", func(in *contextdomain.ResolveInput, r *ResolveService) {
			in.Kinds = []string{contextdomain.KindMemory}
			r.Enabled[contextdomain.KindMemory] = false
		}, specconst.Forbidden, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, st, binding, kp := newResolve()
			in := resolveInput()
			c.mutate(&in, r)
			out, err := r.Resolve(context.Background(), testScope(), in)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if st.glossReads != c.glossRd || st.memReads != 0 || kp.calls != 0 ||
				st.writes != 0 || binding.bindings == 0 && c.glossRd > 0 {
				t.Fatalf("依赖隔离或 0 业务写入不符: %+v / %+v", st, kp)
			}
			if c.want == nil && (len(out.Items) != 0 || out.PolicyRevision == "" ||
				out.ExpiresAt == "" || out.ContextRef != in.ContextRef) {
				t.Fatalf("合法空响应形状不符: %+v", out)
			}
		})
	}
}

// TestResolveIsolationAndWholeFailure 混合类别依赖失败整次拒绝，不部分成功。
func TestResolveIsolationAndWholeFailure(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"知识错版整次不可见", specconst.NotFound, specconst.NotFound},
		{"组合不兼容", specconst.Invalid, specconst.Invalid},
		{"授权依赖故障", specconst.PolicyDown, specconst.PolicyDown},
		{"检索依赖故障", specconst.DependencyDown, specconst.DependencyDown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, st, _, kp := newResolve()
			kp.err = c.err
			in := resolveInput()
			in.Kinds = []string{contextdomain.KindGlossary, contextdomain.KindKnowledge}
			in.ResourceRefs = []contextdomain.Ref{sampleRef("doc-01")}
			if _, err := r.Service.CreateGlossary(context.Background(), testScope(),
				command("key-01"), glossaryCreate()); err != nil {
				t.Fatal(err)
			}
			before := st.writes
			out, err := r.Resolve(context.Background(), testScope(), in)
			if err != c.want || len(out.Items) != 0 {
				t.Fatalf("混合类别出现部分成功: %+v / %v", out, err)
			}
			if st.writes != before || kp.calls != 1 {
				t.Fatalf("解析产生写入或回环: %d / %d", st.writes-before, kp.calls)
			}
		})
	}
}

// TestResolveProjection 响应只含四字段，摘要与引用分离且无 Location/清单/游标。
func TestResolveProjection(t *testing.T) {
	r, _, _, kp := newResolve()
	kp.items = []contextdomain.ContextItem{{Ref: sampleRef("doc-01"),
		Kind: contextdomain.KindKnowledge, Content: "检查环境",
		ContentDigest: DigestOf([]byte("检查环境")), CitationID: "cit-01"}}
	in := resolveInput()
	in.Kinds = []string{contextdomain.KindKnowledge}
	in.ResourceRefs = []contextdomain.Ref{sampleRef("doc-01")}
	out, err := r.Resolve(context.Background(), testScope(), in)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil || len(fields) != 4 {
		t.Fatalf("响应字段不符: %s", raw)
	}
	for _, forbidden := range []string{"Location", "manifest_id", "next_cursor", "cursor"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("响应含禁止字段 %s: %s", forbidden, raw)
		}
	}
}

// citationFake 让知识桥接测试可复用知识访问用例的精确复核形状。
type citationFake struct {
	out      knowledge.CitationList
	err      error
	calls    int
	subjects []string
}

func (f *citationFake) Retrieve(_ context.Context, p application.Principal,
	_ knowledge.RetrievalInput) (knowledge.CitationList, error) {
	f.calls++
	f.subjects = append(f.subjects, p.Subject)
	return f.out, f.err
}

// TestKnowledgeBridge 覆盖同进程复用、缺证阻断与摘要互换拒绝。
func TestKnowledgeBridge(t *testing.T) {
	ref := sampleRef("doc-01")
	citation := knowledge.Citation{ID: "cit-01", Document: knowledge.DocumentVersion{
		ID: ref.ID, VersionID: ref.VersionID, Digest: ref.Digest},
		Title: "部署手册", Excerpt: "检查环境", SourceRef: "source-01",
		FragmentRef: "frag-01", Position: "第1节", UpdatedAt: "2026-12-19T12:00:00Z"}
	cases := []struct {
		name   string
		mutate func(*citationFake)
		want   error
	}{
		{"同进程复用成功", func(*citationFake) {}, nil},
		{"缺证复用阻断", func(f *citationFake) {
			f.out.Items[0].Document.ID = "doc-99"
		}, specconst.NotFound},
		{"精确版本错版", func(f *citationFake) {
			f.out.Items[0].Document.VersionID = "ver-99"
		}, specconst.NotFound},
		{"摘要互换", func(f *citationFake) {
			f.out.Items[0].Document.Digest = DigestOf([]byte(f.out.Items[0].Excerpt))
		}, specconst.NotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := &citationFake{out: knowledge.CitationList{Items: []knowledge.Citation{citation}}}
			c.mutate(src)
			bridge, err := NewKnowledgeBridge(src)
			if err != nil {
				t.Fatal(err)
			}
			out, err := bridge.ResolveKnowledge(context.Background(), testScope(),
				[]contextdomain.Ref{ref}, "部署手册", 10)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want == nil && (len(out) != 1 || out[0].CitationID != "cit-01" ||
				out[0].Ref.Digest != ref.Digest || out[0].ContentDigest == ref.Digest) {
				t.Fatalf("候选摘要或引用不符: %+v", out)
			}
			if src.calls != 1 {
				t.Fatalf("出现 HTTP 回环或重复检索: %d", src.calls)
			}
		})
	}
}

// resolveFixture 让逐类限权与权威故障反例共享同一组计数夹具。
type resolveFixture struct {
	r  *ResolveService
	st *fakeStore
	au *fakeAuthority
	b  *fakeBinding
	kp *fakeKnowledge
}

func newResolveFixture() resolveFixture {
	r, st, b, kp := newResolve()
	return resolveFixture{r: r, st: st, au: r.Service.Authority.(*fakeAuthority), b: b, kp: kp}
}

// resolveCase 是一项解析反例的输入改动、期望码与逐项调用计数。
type resolveCase struct {
	name   string
	mutate func(*contextdomain.ResolveInput, resolveFixture)
	want   error
	ops    []string
	gloss  int
	mem    int
	know   int
	policy int
}

// runResolveCases 统一断言错误码、部分成功、调用计数与 0 业务写入。
func runResolveCases(t *testing.T, cases []resolveCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newResolveFixture()
			in := resolveInput()
			c.mutate(&in, f)
			out, err := f.r.Resolve(context.Background(), testScope(), in)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want != nil && len(out.Items) != 0 {
				t.Fatalf("故障被投影为部分成功: %+v", out)
			}
			if c.want == nil && (out.PolicyRevision != testPolicyRevision ||
				out.ExpiresAt != testPolicyExpires) {
				t.Fatalf("策略修订或最早期限不符: %+v", out)
			}
			if !reflect.DeepEqual(f.au.ops, c.ops) {
				t.Fatalf("未选类别出现验权调用: %v 期望=%v", f.au.ops, c.ops)
			}
			if f.st.glossReads != c.gloss || f.st.memReads != c.mem || f.kp.calls != c.know ||
				f.b.policies != c.policy || f.st.writes != 0 {
				t.Fatalf("调用计数或业务写入不符: 验权=%v 存储=%+v 知识=%d 策略=%d 写入=%d",
					f.au.ops, f.st, f.kp.calls, f.b.policies, f.st.writes)
			}
		})
	}
}

// TestResolveAuthorityChain 核对类别启用、逐类限权与可信绑定的边界。
func TestResolveAuthorityChain(t *testing.T) {
	runResolveCases(t, []resolveCase{
		{"仅词库主路径", func(*contextdomain.ResolveInput, resolveFixture) {}, nil,
			[]string{actionContextResolve, actionGlossaryList}, 1, 0, 0, 1},
		{"未启用类别", func(in *contextdomain.ResolveInput, f resolveFixture) {
			in.Kinds = []string{contextdomain.KindMemory}
			f.r.Enabled[contextdomain.KindMemory] = false
		}, specconst.Forbidden, []string{actionContextResolve}, 0, 0, 0, 0},
		{"非法类别", func(in *contextdomain.ResolveInput, _ resolveFixture) {
			in.Kinds = []string{"UNKNOWN"}
		}, specconst.Invalid, nil, 0, 0, 0, 0},
		{"缺可信绑定", func(_ *contextdomain.ResolveInput, f resolveFixture) {
			f.b.bindingErr = specconst.NotFound
		}, specconst.NotFound, []string{actionContextResolve}, 0, 0, 0, 0},
		{"绑定错版或不可核", func(_ *contextdomain.ResolveInput, f resolveFixture) {
			f.b.bindingErr = specconst.DependencyDown
		}, specconst.DependencyDown, []string{actionContextResolve}, 0, 0, 0, 0},
		{"授权依赖不可用", func(_ *contextdomain.ResolveInput, f resolveFixture) {
			f.au.verifyErr = specconst.PolicyDown
		}, specconst.PolicyDown, []string{actionContextResolve}, 0, 0, 0, 0},
		{"逐类限权失败整次拒绝", func(in *contextdomain.ResolveInput, f resolveFixture) {
			in.Kinds = []string{contextdomain.KindGlossary, contextdomain.KindMemory}
			f.au.kindErr = map[string]error{actionMemoryList: specconst.DependencyDown}
		}, specconst.DependencyDown,
			[]string{actionContextResolve, actionGlossaryList, actionMemoryList}, 0, 0, 0, 0},
	})
}

// TestResolvePolicyAndIsolation 核对策略修订、最早期限与混合类别隔离。
func TestResolvePolicyAndIsolation(t *testing.T) {
	runResolveCases(t, []resolveCase{
		{"策略依赖不可用", func(_ *contextdomain.ResolveInput, f resolveFixture) {
			f.b.policyErr = specconst.DependencyDown
		}, specconst.DependencyDown, []string{actionContextResolve, actionGlossaryList}, 1, 0, 0, 1},
		{"策略期限不可证", func(_ *contextdomain.ResolveInput, f resolveFixture) {
			f.b.expires = ""
		}, specconst.PolicyDown, []string{actionContextResolve, actionGlossaryList}, 1, 0, 0, 1},
		{"策略期限格式非法", func(_ *contextdomain.ResolveInput, f resolveFixture) {
			f.b.expires = "2027-01-01T08:00:00+08:00"
		}, specconst.PolicyDown, []string{actionContextResolve, actionGlossaryList}, 1, 0, 0, 1},
		{"知识类别错版", func(in *contextdomain.ResolveInput, f resolveFixture) {
			in.Kinds = []string{contextdomain.KindKnowledge}
			in.ResourceRefs = []contextdomain.Ref{sampleRef("doc-01")}
			f.kp.wrong = true
		}, specconst.NotFound, []string{actionContextResolve, actionKnowledgeResolve}, 0, 0, 1, 0},
		{"混合类别故障不降级为空", func(in *contextdomain.ResolveInput, f resolveFixture) {
			in.Kinds = []string{contextdomain.KindGlossary, contextdomain.KindKnowledge}
			in.ResourceRefs = []contextdomain.Ref{sampleRef("doc-01")}
			f.kp.err = specconst.DependencyDown
		}, specconst.DependencyDown,
			[]string{actionContextResolve, actionGlossaryList, actionKnowledgeResolve}, 1, 0, 1, 0},
	})
}

// TestKnowledgeBridgeRevalidatesEveryInjection 打开、注入、换接收人与恢复均在线复核原引用。
func TestKnowledgeBridgeRevalidatesEveryInjection(t *testing.T) {
	ref := sampleRef("doc-01")
	citation := knowledge.Citation{ID: "cit-01", Document: knowledge.DocumentVersion{
		ID: ref.ID, VersionID: ref.VersionID, Digest: ref.Digest},
		Title: "部署手册", Excerpt: "检查环境", SourceRef: "source-01",
		FragmentRef: "frag-01", Position: "第1节", UpdatedAt: "2026-12-19T12:00:00Z"}
	cases := []struct {
		name    string
		subject string
		err     error
	}{
		{"打开", "alice", nil},
		{"注入", "alice", nil},
		{"换接收人", "bob", nil},
		{"撤权后再次注入", "bob", specconst.NotFound},
		{"授权依赖不可用", "bob", specconst.PolicyDown},
		{"恢复", "alice", nil},
	}
	src := &citationFake{out: knowledge.CitationList{Items: []knowledge.Citation{citation}}}
	bridge, err := NewKnowledgeBridge(src)
	if err != nil {
		t.Fatal(err)
	}
	subjects := []string{}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src.err = c.err
			out, got := bridge.ResolveKnowledge(context.Background(),
				Scope{Environment: "env-test", Tenant: "tenant-test", Actor: c.subject},
				[]contextdomain.Ref{ref}, "部署手册", 10)
			subjects = append(subjects, c.subject)
			if got != c.err || src.calls != i+1 || !reflect.DeepEqual(src.subjects, subjects) {
				t.Fatalf("出现缓存或重复检索: 错误=%v 调用=%d 主体=%v", got, src.calls, src.subjects)
			}
			if c.err != nil {
				if len(out) != 0 {
					t.Fatalf("故障后仍返回旧摘录: %+v", out)
				}
				return
			}
			if len(out) != 1 || out[0].CitationID != "cit-01" ||
				out[0].Ref.VersionID != ref.VersionID || out[0].Ref.Digest != ref.Digest ||
				out[0].ContentDigest == ref.Digest || out[0].ContentDigest == "" {
				t.Fatalf("候选引用或摘要不符: %+v", out)
			}
		})
	}
}
