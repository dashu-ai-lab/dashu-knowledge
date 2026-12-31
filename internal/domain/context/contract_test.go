package contextdomain

import (
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

const sampleDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func sampleRef() Ref { return Ref{ID: "doc-01", VersionID: "ver-01", Digest: sampleDigest} }

// TestStrongTag 覆盖缺头、弱标签、通配符、列表与合法单个强标签。
func TestStrongTag(t *testing.T) {
	cases := []struct {
		name, header, tag string
		want              error
	}{
		{"缺头", "", "", specconst.Missing},
		{"弱标签", `W/"rev-1"`, "", specconst.Invalid},
		{"通配符", "*", "", specconst.Invalid},
		{"列表", `"rev-1", "rev-2"`, "", specconst.Invalid},
		{"未闭合", `"rev-1`, "", specconst.Invalid},
		{"空标签", `""`, "", specconst.Invalid},
		{"合法强标签", `"rev-media-1"`, "rev-media-1", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tag, err := StrongTag(c.header)
			if err != c.want || tag != c.tag {
				t.Fatalf("标签=%q 错误=%v 期望=%q/%v", tag, err, c.tag, c.want)
			}
		})
	}
}

// TestIdempotencyKey 拒绝缺头、非法字符与超长原键。
func TestIdempotencyKey(t *testing.T) {
	cases := []struct {
		name, key string
		want      error
	}{
		{"缺头", "", specconst.Missing},
		{"合法", "key_01.v2:A-b", nil},
		{"非法字符", "key/01", specconst.Invalid},
		{"超长", strings.Repeat("a", specconst.MaxIdentifierLen+1), specconst.Invalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := IdempotencyKey(c.key)
			if err != c.want || c.want == nil && got != c.key {
				t.Fatalf("原键=%q 错误=%v 期望=%v", got, err, c.want)
			}
		})
	}
}

// TestGlossaryPatchRejectsMixedChange 内容修改与单独失效互斥，空改动也拒绝。
func TestGlossaryPatchRejectsMixedChange(t *testing.T) {
	text, synonyms := "新说明", []string{"发布"}
	cases := []struct {
		name string
		in   GlossaryPatch
		want error
	}{
		{"内容修改", GlossaryPatch{Definition: &text}, nil},
		{"同义词修改", GlossaryPatch{Synonyms: &synonyms}, nil},
		{"单独失效", GlossaryPatch{State: StateInvalidated}, nil},
		{"混改", GlossaryPatch{State: StateInvalidated, Definition: &text}, specconst.Invalid},
		{"仅批准字段", GlossaryPatch{ApprovalRef: "approval-01"}, specconst.Invalid},
		{"非法来源", GlossaryPatch{SourceRef: &Ref{}}, specconst.Invalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.in.Validate(); err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
		})
	}
}

// TestMemoryCreateRejectsExclusiveContent 恰一内容与来源条件不得由内联文本绕过。
func TestMemoryCreateRejectsExclusiveContent(t *testing.T) {
	text, ref := "短文本", sampleRef()
	base := func() MemoryCreate {
		return MemoryCreate{ScopeKind: ScopePersonal, ScopeRef: "alice", Content: &text,
			Confidence: "0.75", ExpiresAt: "2027-01-01T00:00:00Z"}
	}
	cases := []struct {
		name   string
		mutate func(*MemoryCreate)
		want   error
	}{
		{"单有内联文本不足", func(*MemoryCreate) {}, specconst.Invalid},
		{"员工确认自有短文本", func(in *MemoryCreate) { in.EmployeeSelf = true }, nil},
		{"同时给内容与引用", func(in *MemoryCreate) { in.ContentRef = &ref }, specconst.Invalid},
		{"都为空", func(in *MemoryCreate) { in.Content = nil }, specconst.Invalid},
		{"无证外部引用", func(in *MemoryCreate) {
			in.Content, in.ContentRef = nil, &ref
		}, specconst.Invalid},
		{"非 UTC 期限", func(in *MemoryCreate) {
			in.ExpiresAt = "2027-01-01T08:00:00+08:00"
		}, specconst.Invalid},
		{"置信度越界", func(in *MemoryCreate) { in.Confidence = "1.2" }, specconst.Invalid},
		{"共享范围缺批准", func(in *MemoryCreate) {
			in.ScopeKind, in.EmployeeSelf = ScopeTeam, true
		}, specconst.Missing},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base()
			c.mutate(&in)
			if err := in.Validate(); err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
		})
	}
}

// TestSourceEventAndScopeRules 批准与可信源事件分支独立，个人范围不自动提升。
func TestSourceEventAndScopeRules(t *testing.T) {
	if !ScopeNeedsApproval(ScopeEnterprise) || ScopeNeedsApproval(ScopePersonal) {
		t.Fatal("范围批准规则不符")
	}
	cases := []struct {
		name, event string
		authority   bool
		want        error
	}{
		{"权威可证事件", "event-01", true, nil},
		{"自报事件", "event-01", false, specconst.Forbidden},
		{"权威缺事件", "", true, specconst.Missing},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := ValidateSourceEvent(c.event, c.authority); err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
		})
	}
	if err := ValidateScope("UNKNOWN", "x"); err != specconst.Invalid ||
		!ValidRef(sampleRef()) || !ValidUTC("2027-01-01T00:00:00Z") {
		t.Fatal("基础边界校验不符")
	}
	approvalCases := []struct {
		name string
		kind ScopeKind
		ref  string
		want error
	}{
		{"个人范围不得携带批准提升", ScopePersonal, "approval-01", specconst.Invalid},
		{"共享范围缺批准", ScopeTeam, "", specconst.Missing},
		{"批准引用格式非法", ScopeTeam, "bad/id", specconst.Invalid},
	}
	for _, c := range approvalCases {
		t.Run(c.name, func(t *testing.T) {
			if err := ValidateApproval(c.kind, c.ref); err != c.want {
				t.Fatalf("批准绑定=%v 期望=%v", err, c.want)
			}
		})
	}
}
