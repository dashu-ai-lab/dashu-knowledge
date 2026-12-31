package knowledgeapp

import (
	"context"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

func validInput() knowledge.RetrievalInput {
	return knowledge.RetrievalInput{ResourceIDs: []string{"kb-01"}, Query: "部署手册"}
}

func principal() application.Principal {
	return application.Principal{Tenant: "tenant", Environment: "test",
		Client: "bff", Subject: "alice", EmployeeDelegated: true}
}

func TestRetrieveFailureBranches(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*fakePorts)
		want   error
		recall int
	}{
		{"自报 ID 无可信绑定", func(f *fakePorts) { f.bindings = nil }, specconst.NotFound, 0},
		{"错版不可见", func(f *fakePorts) {
			f.bindings[0].VersionID = "ver-99"
			f.permitErr = specconst.NotFound
		}, specconst.NotFound, 0},
		{"绑定权威故障", func(f *fakePorts) { f.bindingErr = specconst.PolicyDown }, specconst.PolicyDown, 0},
		{"源 ACL 故障", func(f *fakePorts) { f.permitErr = specconst.PolicyDown }, specconst.PolicyDown, 0},
		{"授权文档集合为空", func(f *fakePorts) { f.permit.Documents = nil }, nil, 0},
		{"确证不兼容组合", func(f *fakePorts) { f.permit.Incompatible = true }, specconst.Invalid, 0},
		{"组合能力不可核", func(f *fakePorts) { f.permit.Verifiable = false }, specconst.DependencyDown, 0},
		{"无权操作", func(f *fakePorts) { f.permit.Allowed = false }, specconst.Forbidden, 0},
		{"缺员工委托", func(f *fakePorts) { f.permit.RequireEmployee = true }, specconst.Forbidden, 0},
		{"已验真员工委托", func(f *fakePorts) { f.permit.RequireEmployee = true }, nil, 1},
		{"索引超时", func(f *fakePorts) { f.indexErr = specconst.UpstreamTimeout }, specconst.UpstreamTimeout, 1},
		{"投影权威不可用", func(f *fakePorts) { f.projectErr = specconst.PolicyDown }, specconst.PolicyDown, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, f := setup(t)
			c.mutate(f)
			var p application.Principal
			if c.name == "缺员工委托" {
				p = application.Principal{Tenant: "tenant", Environment: "test", Client: "bff"}
			} else {
				p = principal()
			}
			out, err := s.Retrieve(context.Background(), p, validInput())
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if f.searches != c.recall {
				t.Fatalf("召回次数=%d 期望=%d", f.searches, c.recall)
			}
			if err == nil && (out.NextCursor != nil || out.Items == nil) {
				t.Fatalf("成功响应必须带空数组与 null 游标: %+v", out)
			}
		})
	}
}

func TestRetrieveOrderAndBackfill(t *testing.T) {
	s, f := setup(t)
	f.permit.Groups = []string{"group-a"}
	f.groups["group-a"] = []application.Candidate{
		defaultCandidate("cit-01"), defaultCandidate("cit-02"), defaultCandidate("cit-03"),
	}
	f.revoked["cit-02"] = true
	in := validInput()
	limit := 2
	in.Limit = &limit
	out, err := s.Retrieve(context.Background(), principal(), in)
	if err != nil || len(out.Items) != 2 || out.Items[0].ID != "cit-01" ||
		out.Items[1].ID != "cit-03" || f.searches != 1 {
		t.Fatalf("原窗口补位或分组单次召回不符: %+v / 次数=%d / 错误=%v", out, f.searches, err)
	}
}

func TestRetrieveRejectsVersionSubstitution(t *testing.T) {
	s, f := setup(t)
	f.wrongVer["cit-01"] = true
	if _, err := s.Retrieve(context.Background(), principal(), validInput()); err != specconst.NotFound {
		t.Fatalf("精确版本被替换未阻断: %v", err)
	}
}

func TestRetrieveOneCallPerCompatibleGroup(t *testing.T) {
	s, f := setup(t)
	f.bindings = append(defaultBindings(), application.Binding{
		ResourceID: "kb-02", VersionID: "ver-01",
		Digest: specconst.DigestPrefix + "b", Group: "group-b",
	})
	f.bindings[1].Digest = specconst.DigestPrefix +
		"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	f.permit.Groups = []string{"group-a", "group-b"}
	f.groups["group-b"] = []application.Candidate{}
	in := knowledge.RetrievalInput{ResourceIDs: []string{"kb-01", "kb-02"}, Query: "部署手册"}
	if _, err := s.Retrieve(context.Background(), principal(), in); err != nil || f.searches != 2 {
		t.Fatalf("兼容组应各召回一次: 次数=%d 错误=%v", f.searches, err)
	}
}

func TestNewRequiresAllPorts(t *testing.T) {
	if _, err := New(nil, nil, nil, nil); err == nil {
		t.Fatal("端口不全不得构造用例")
	}
}
