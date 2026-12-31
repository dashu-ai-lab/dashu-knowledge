package knowledge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

func TestDecodeRetrieval(t *testing.T) {
	ids := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = "kb-" + string(rune('a'+i))
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	cases := []struct {
		name, body string
		want       error
	}{
		{"合法最小请求", `{"resource_ids":["kb-01"],"query":"部署手册"}`, nil},
		{"合法带项目与上限", `{"resource_ids":["kb-01"],"query":"部署手册","project_ref":"p1","limit":5}`, nil},
		{"合法空集合边界", `{"resource_ids":["kb-01"],"query":"部署手册","limit":1}`, nil},
		{"缺少必填", `{"query":"部署手册"}`, specconst.Missing},
		{"空资源数组", `{"resource_ids":[],"query":"部署手册"}`, specconst.Missing},
		{"17 个资源", `{"resource_ids":` + ids(17) + `,"query":"部署手册"}`, specconst.Invalid},
		{"重复资源 ID", `{"resource_ids":["kb-01","kb-01"],"query":"部署手册"}`, specconst.Invalid},
		{"limit 越界", `{"resource_ids":["kb-01"],"query":"部署手册","limit":51}`, specconst.Invalid},
		{"超长查询", `{"resource_ids":["kb-01"],"query":"` + strings.Repeat("x", 2001) + `"}`, specconst.Invalid},
		{"旧 knowledge_base_refs", `{"knowledge_base_refs":["kb-01"],"query":"部署手册"}`, specconst.InvalidFormat},
		{"旧 top_k", `{"resource_ids":["kb-01"],"query":"部署手册","top_k":3}`, specconst.InvalidFormat},
		{"未知字段", `{"resource_ids":["kb-01"],"query":"q","api_key":"secret"}`, specconst.InvalidFormat},
		{"重复键", `{"resource_ids":["kb-01"],"resource_ids":["kb-02"],"query":"q"}`, specconst.InvalidFormat},
		{"非对象", `[]`, specconst.InvalidFormat},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in, err := DecodeRetrieval([]byte(c.body))
			if err != c.want {
				t.Fatalf("解析错误=%v 期望=%v", err, c.want)
			}
			if err == nil && (in.EffectiveLimit() < 1 || in.EffectiveLimit() > specconst.MaxLimit) {
				t.Fatalf("默认上限不合法: %d", in.EffectiveLimit())
			}
		})
	}
}

func TestValidateCitation(t *testing.T) {
	valid := Citation{
		ID: "cit-01", Document: DocumentVersion{"doc-01", "ver-01", specconst.DigestPrefix + strings.Repeat("a", 64)},
		Title: "部署手册", Excerpt: "检查目标环境", SourceRef: "source-01",
		FragmentRef: "frag-01", Position: "第1节", UpdatedAt: "2026-12-19T12:00:00Z",
	}
	cases := []struct {
		name   string
		mutate func(*Citation)
		valid  bool
	}{
		{"合法引用", func(*Citation) {}, true},
		{"UTC 偏移形式", func(c *Citation) { c.UpdatedAt = "2026-12-19T12:00:00+00:00" }, true},
		{"非 UTC 时间", func(c *Citation) { c.UpdatedAt = "2026-12-19T12:00:00+08:00" }, false},
		{"非法摘要", func(c *Citation) { c.Document.Digest = "sha256:BAD" }, false},
		{"空标题", func(c *Citation) { c.Title = "" }, false},
		{"超长片段", func(c *Citation) { c.Excerpt = strings.Repeat("x", 4097) }, false},
		{"非法引用 ID", func(c *Citation) { c.ID = "bad/id" }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			item := valid
			c.mutate(&item)
			if (ValidateCitation(item) == nil) != c.valid {
				t.Fatalf("引用校验结果不符: %+v", item)
			}
		})
	}
}

func TestCitationListCursorAlwaysNull(t *testing.T) {
	b, err := json.Marshal(CitationList{Items: []Citation{}})
	if err != nil || !strings.Contains(string(b), `"next_cursor":null`) ||
		!strings.Contains(string(b), `"items":[]`) {
		t.Fatalf("空结果必须带 null 游标: %s", b)
	}
}
