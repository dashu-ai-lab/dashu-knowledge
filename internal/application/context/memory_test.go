package contextapp

import (
	"context"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

func memoryCreate() contextdomain.MemoryCreate {
	text := "短文本"
	return contextdomain.MemoryCreate{ScopeKind: contextdomain.ScopePersonal, ScopeRef: "alice",
		Content: &text, Confidence: "0.75", ExpiresAt: "2027-01-01T00:00:00Z", EmployeeSelf: true}
}

// TestCreateMemoryRejectsInvalidContent 覆盖互斥、无证外部引用与合法自有短文本来源 Ref。
func TestCreateMemoryRejectsInvalidContent(t *testing.T) {
	ref := sampleRef("source-01")
	cases := []struct {
		name   string
		mutate func(*contextdomain.MemoryCreate)
		want   error
	}{
		{"合法自有短文本", func(*contextdomain.MemoryCreate) {}, nil},
		{"同时给内容与引用", func(in *contextdomain.MemoryCreate) { in.ContentRef = &ref }, specconst.Invalid},
		{"都为空", func(in *contextdomain.MemoryCreate) { in.Content = nil }, specconst.Invalid},
		{"无证外部引用", func(in *contextdomain.MemoryCreate) {
			in.Content, in.ContentRef, in.SourceRef = nil, &ref, nil
		}, specconst.Invalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, _, _ := newFakes()
			in := memoryCreate()
			c.mutate(&in)
			out, err := svc.CreateMemory(context.Background(), testScope(), command("key-01"), in)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want == nil && !strings.Contains(string(out.Receipt), `"source_ref":{"id":`) {
				t.Fatalf("可信员工确认分支未生成来源 Ref: %s", out.Receipt)
			}
		})
	}
}

// TestCorrectAndInvalidateHideContent 纠正沿用范围/期限/置信度，纠正与失效回执不带正文。
func TestCorrectAndInvalidateHideContent(t *testing.T) {
	text, reason := "新短文本", "来源已撤权"
	cases := []struct {
		name string
		run  func(*Service, string, Command) (Result, error)
	}{
		{"纠正", func(s *Service, id string, cmd Command) (Result, error) {
			return s.CorrectMemory(context.Background(), testScope(), id, cmd,
				contextdomain.MemoryCorrection{Content: &text, Reason: reason,
					SourceRef: refPtr("source-02")})
		}},
		{"失效", func(s *Service, id string, cmd Command) (Result, error) {
			return s.InvalidateMemory(context.Background(), testScope(), id, cmd,
				contextdomain.MemoryInvalidation{Reason: reason})
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, st, _ := newFakes()
			base, err := svc.CreateMemory(context.Background(), testScope(), command("key-01"), memoryCreate())
			if err != nil {
				t.Fatal(err)
			}
			cmd := command("key-02")
			cmd.EntryID, cmd.Memory = base.EntryID, true
			cmd.IfMatch = `"` + base.ETag + `"`
			out, err := c.run(svc, base.EntryID, cmd)
			if err != nil {
				t.Fatalf("%s失败: %v", c.name, err)
			}
			body := string(out.Receipt)
			if strings.Contains(body, `"content":`) || strings.Contains(body, "短文本") {
				t.Fatalf("%s回执泄露正文: %s", c.name, body)
			}
			for _, field := range []string{`"scope_kind":"PERSONAL"`, `"confidence":"0.75"`,
				`"expires_at":"2027-01-01T00:00:00Z"`} {
				if !strings.Contains(body, field) {
					t.Fatalf("%s回执缺少沿用字段 %s: %s", c.name, field, body)
				}
			}
			if c.name == "失效" {
				if _, _, err = svc.GetMemory(context.Background(), testScope(), base.EntryID); err != specconst.NotFound {
					t.Fatalf("失效后详情仍可读: %v", err)
				}
			}
			if st.writes != 2 {
				t.Fatalf("%s未生成新版本: %d", c.name, st.writes)
			}
		})
	}
}

func refPtr(id string) *contextdomain.Ref {
	ref := sampleRef(id)
	return &ref
}

// TestHiddenReadsDoNotLeakHistory 撤权或失效后详情与列表按 404001 隐藏，不返历史正文。
func TestHiddenReadsDoNotLeakHistory(t *testing.T) {
	cases := []struct {
		name       string
		invalidate bool
		revoke     bool
		listWant   error
	}{
		{"失效后读", true, false, nil},
		{"撤权后读", false, true, specconst.NotFound},
		{"失效并撤权后读", true, true, specconst.NotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, scope := context.Background(), testScope()
			svc, _, au := newFakes()
			glossary, err := svc.CreateGlossary(ctx, scope, command("key-g-01"), glossaryCreate())
			if err != nil {
				t.Fatal(err)
			}
			memory, err := svc.CreateMemory(ctx, scope, command("key-m-01"), memoryCreate())
			if err != nil {
				t.Fatal(err)
			}
			if c.invalidate {
				invalidateBoth(t, svc, glossary.EntryID, glossary.ETag, memory.EntryID, memory.ETag)
			}
			if c.revoke {
				au.verifyErr = specconst.Forbidden
			}
			g, _, gErr := svc.GetGlossary(ctx, scope, glossary.EntryID)
			m, _, mErr := svc.GetMemory(ctx, scope, memory.EntryID)
			if gErr != specconst.NotFound || mErr != specconst.NotFound ||
				g.Definition != "" || len(g.Synonyms) != 0 || m.Content != "" {
				t.Fatalf("详情泄露历史正文: 词库=%+v/%v 记忆=%+v/%v", g, gErr, m, mErr)
			}
			gp, gpErr := svc.ListGlossary(ctx, scope, PageQuery{})
			mp, mpErr := svc.ListMemory(ctx, scope, PageQuery{})
			if gpErr != c.listWant || mpErr != c.listWant {
				t.Fatalf("列表隐藏口径不符: %v / %v 期望=%v", gpErr, mpErr, c.listWant)
			}
			for _, item := range gp.Items {
				if item.Definition != "" || len(item.Synonyms) != 0 {
					t.Fatalf("列表泄露词库历史正文: %+v", item)
				}
			}
			for _, item := range mp.Items {
				if item.Content != "" {
					t.Fatalf("列表泄露记忆历史正文: %+v", item)
				}
			}
		})
	}
}

// invalidateBoth 以强标签条件写同事务切换词库与记忆的当前版本。
func invalidateBoth(t *testing.T, svc *Service, gid, gtag, mid, mtag string) {
	t.Helper()
	ctx, scope := context.Background(), testScope()
	gcmd := command("key-g-02")
	gcmd.NeedsIfMatch, gcmd.IfMatch = true, `"`+gtag+`"`
	if _, err := svc.PatchGlossary(ctx, scope, gid, gcmd,
		contextdomain.GlossaryPatch{State: contextdomain.StateInvalidated}); err != nil {
		t.Fatal(err)
	}
	mcmd := command("key-m-02")
	mcmd.EntryID, mcmd.Memory, mcmd.IfMatch = mid, true, `"`+mtag+`"`
	if _, err := svc.InvalidateMemory(ctx, scope, mid, mcmd,
		contextdomain.MemoryInvalidation{Reason: "来源已撤权"}); err != nil {
		t.Fatal(err)
	}
}
