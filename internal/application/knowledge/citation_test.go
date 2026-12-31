package knowledgeapp

import (
	"context"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// TestReadCitationRevalidates 每次读回都按原引用 ID 在线复核，不接受缓存或版本替换。
func TestReadCitationRevalidates(t *testing.T) {
	cases := []struct {
		name   string
		id     string
		mutate func(*fakePorts)
		want   error
	}{
		{"原精确版本读回", "cit-01", func(*fakePorts) {}, nil},
		{"非法引用 ID", "bad/id", func(*fakePorts) {}, specconst.Invalid},
		{"引用未登记", "cit-99", func(*fakePorts) {}, specconst.NotFound},
		{"撤权后不可见", "cit-01", func(f *fakePorts) { f.revoked["cit-01"] = true }, specconst.NotFound},
		{"无权主体不泄露", "cit-01", func(f *fakePorts) { f.forbidden["cit-01"] = true }, specconst.NotFound},
		{"当前版替换被拒", "cit-01", func(f *fakePorts) { f.wrongVer["cit-01"] = true }, specconst.NotFound},
		{"解析权威不可用", "cit-01", func(f *fakePorts) {
			f.resolveErr = specconst.DependencyDown
		}, specconst.DependencyDown},
		{"投影权威不可用", "cit-01", func(f *fakePorts) {
			f.projectErr = specconst.PolicyDown
		}, specconst.PolicyDown},
		{"解析权限故障隐藏对象", "cit-01", func(f *fakePorts) {
			f.resolveErr = specconst.Forbidden
		}, specconst.NotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, f := setup(t)
			c.mutate(f)
			item, err := s.ReadCitation(context.Background(), principal(), c.id)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want == nil && (item.ID != c.id || item.Document.VersionID != "ver-01") {
				t.Fatalf("读回结果不是原精确版本: %+v", item)
			}
			// 失败路径不得带出旧摘录、标题或当前版摘要。
			if c.want != nil && (item.Excerpt != "" || item.Title != "" || item.Document.Digest != "") {
				t.Fatalf("失败响应泄露隐藏对象内容: %+v", item)
			}
		})
	}
}

// TestReadCitationDoesNotRecall 读回只调用解析与投影，不重新召回或重复消费候选。
func TestReadCitationDoesNotRecall(t *testing.T) {
	s, f := setup(t)
	if _, err := s.ReadCitation(context.Background(), principal(), "cit-01"); err != nil {
		t.Fatalf("基线读回失败: %v", err)
	}
	if f.searches != 0 {
		t.Fatalf("读回发起了重新召回: %d", f.searches)
	}
}
