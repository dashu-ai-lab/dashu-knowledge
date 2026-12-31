package knowledgeapp

import (
	"context"
	"strings"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// fakePorts 通过构造函数注入替代绑定权威、源 ACL、索引与引用投影。
type fakePorts struct {
	bindings   []application.Binding
	bindingErr error
	permit     application.Permit
	permitErr  error
	groups     map[string][]application.Candidate
	indexErr   error
	searches   int
	revoked    map[string]bool
	forbidden  map[string]bool
	wrongVer   map[string]bool
	projectErr error
	resolved   map[string]application.Candidate
	resolveErr error
}

func defaultBindings() []application.Binding {
	return []application.Binding{{
		ResourceID: "kb-01", VersionID: "ver-01",
		Digest: specconst.DigestPrefix + strings.Repeat("a", 64), Group: "group-a",
	}}
}

func defaultCandidate(id string) application.Candidate {
	return application.Candidate{
		ID: id, VersionID: "ver-01",
		Digest: specconst.DigestPrefix + strings.Repeat("a", 64),
		Group:  "group-a", SourceRef: "source-01", FragmentRef: "frag-01", DatasetID: "kb-01",
	}
}

func (f *fakePorts) Expected(context.Context, application.Principal, []string) ([]application.Binding, error) {
	return f.bindings, f.bindingErr
}

func (f *fakePorts) PermitSearch(context.Context, application.Principal,
	[]application.Binding) (application.Permit, error) {
	return f.permit, f.permitErr
}

func (f *fakePorts) Search(_ context.Context, _ application.Principal,
	req application.SearchRequest) ([]application.Candidate, error) {
	f.searches++
	if f.indexErr != nil {
		return nil, f.indexErr
	}
	return f.groups[req.Group], nil
}

func (f *fakePorts) Project(_ context.Context, _ application.Principal,
	c application.Candidate) (knowledge.Citation, error) {
	if f.projectErr != nil {
		return knowledge.Citation{}, f.projectErr
	}
	if f.revoked[c.ID] || f.forbidden[c.ID] {
		return knowledge.Citation{}, specconst.NotFound
	}
	version := c.VersionID
	if f.wrongVer[c.ID] {
		version = "ver-02"
	}
	return knowledge.Citation{
		ID: c.ID, Document: knowledge.DocumentVersion{
			ID: "doc-01", VersionID: version, Digest: c.Digest,
		},
		Title: "部署手册", Excerpt: "检查目标环境", SourceRef: c.SourceRef,
		FragmentRef: c.FragmentRef, Position: "第1节", UpdatedAt: "2026-12-19T12:00:00Z",
	}, nil
}

func (f *fakePorts) Resolve(_ context.Context, _ application.Principal,
	id string) (application.Candidate, error) {
	if f.resolveErr != nil {
		return application.Candidate{}, f.resolveErr
	}
	c, ok := f.resolved[id]
	if !ok {
		return application.Candidate{}, specconst.NotFound
	}
	return c, nil
}

// setup 提供合法基线：绑定、权限、一个候选与解析映射齐备。
func setup(t interface{ Helper() }) (*Service, *fakePorts) {
	t.Helper()
	f := &fakePorts{
		bindings: defaultBindings(),
		permit: application.Permit{Allowed: true, Verifiable: true,
			Documents: []string{"doc-01"}, Groups: []string{"group-a"}, PolicyRevision: "policy-01"},
		groups:  map[string][]application.Candidate{"group-a": {defaultCandidate("cit-01")}},
		revoked: map[string]bool{}, forbidden: map[string]bool{}, wrongVer: map[string]bool{},
		resolved: map[string]application.Candidate{"cit-01": defaultCandidate("cit-01")},
	}
	s, err := New(f, f, f, f)
	if err != nil {
		panic(err)
	}
	return s, f
}
