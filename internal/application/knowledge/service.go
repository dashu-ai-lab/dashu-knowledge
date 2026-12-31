// Package knowledgeapp 实现知识访问应用用例：先限权后召回、返回前精确复核。
// 事务与网络细节由基础设施实现，本包只编排端口并划分失败语义。
package knowledgeapp

import (
	"context"
	"errors"
	"fmt"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// Service 组合检索所需的四个窄端口，任何缺省都必须显式传 nil 并被拒绝。
type Service struct {
	Bindings   application.BindingAuthority
	Authority  application.ResourceAuthority
	Index      application.RetrievalIndex
	Projection application.CitationProjection
}

// New 要求四个端口齐备，避免部分装配产生绕过权威的路径。
func New(b application.BindingAuthority, a application.ResourceAuthority,
	i application.RetrievalIndex, p application.CitationProjection) (*Service, error) {
	if b == nil || a == nil || i == nil || p == nil {
		return nil, fmt.Errorf("%w: 知识访问用例需要绑定、权限、索引与投影端口", specconst.Internal)
	}
	return &Service{Bindings: b, Authority: a, Index: i, Projection: p}, nil
}

// Retrieve 按固定顺序执行：可信绑定 → 源 ACL/组合资格 → 分组召回 → 返回前复核。
func (s *Service) Retrieve(ctx context.Context, p application.Principal,
	in knowledge.RetrievalInput) (knowledge.CitationList, error) {
	out := knowledge.CitationList{Items: []knowledge.Citation{}}
	bindings, err := s.Bindings.Expected(ctx, p, in.ResourceIDs)
	platform.LogStep(ctx, "binding_authority", "", err)
	if err != nil {
		return out, faultOr(err, specconst.PolicyDown)
	}
	if !covers(bindings, in.ResourceIDs) {
		return out, specconst.NotFound
	}
	permit, err := s.Authority.PermitSearch(ctx, p, bindings)
	platform.LogStep(ctx, "resource_authority", "", err)
	if err != nil {
		return out, faultOr(err, specconst.PolicyDown)
	}
	if err = checkPermit(permit, p); err != nil {
		platform.LogStep(ctx, "permit_decision", "", err)
		return out, err
	}
	platform.LogStep(ctx, "permit_decision", "", nil)
	if len(permit.Documents) == 0 {
		return out, nil
	}
	candidates, err := s.recall(ctx, p, in, bindings, permit.Groups)
	platform.LogStep(ctx, "retrieval_recall", "", err)
	if err != nil {
		return knowledge.CitationList{}, err
	}
	projected, err := s.project(ctx, p, candidates, in.EffectiveLimit())
	platform.LogStep(ctx, "citation_projection", "", err)
	return projected, err
}

// covers 只核对可信绑定覆盖请求资源，不接受请求自报版本充当证明。
func covers(bindings []application.Binding, ids []string) bool {
	if len(bindings) == 0 || len(bindings) != len(ids) {
		return false
	}
	seen := map[string]bool{}
	for _, b := range bindings {
		if !knowledge.ValidID(b.ResourceID) || !knowledge.ValidID(b.VersionID) ||
			!knowledge.ValidDigest(b.Digest) || b.Group == "" || seen[b.ResourceID] {
			return false
		}
		seen[b.ResourceID] = true
	}
	for _, id := range ids {
		if !seen[id] {
			return false
		}
	}
	return true
}

// checkPermit 区分无权、依赖故障、能力不可核与确证不兼容组合。
func checkPermit(permit application.Permit, p application.Principal) error {
	if !permit.Allowed || permit.RequireEmployee && !p.EmployeeDelegated {
		return specconst.Forbidden
	}
	if !permit.Verifiable {
		return specconst.DependencyDown
	}
	if permit.Incompatible {
		return specconst.Invalid
	}
	if permit.PolicyRevision == "" {
		return specconst.PolicyDown
	}
	return nil
}

// recall 每个可共同检索组只发一次原生召回，保留原生顺序，不比较异构分值。
func (s *Service) recall(ctx context.Context, p application.Principal, in knowledge.RetrievalInput,
	bindings []application.Binding, groups []string) ([]application.Candidate, error) {
	out := []application.Candidate{}
	seen := map[string]bool{}
	for _, group := range groups {
		ids := datasetIDs(bindings, group)
		if len(ids) == 0 || seen[group] {
			continue
		}
		seen[group] = true
		items, err := s.Index.Search(ctx, p, application.SearchRequest{
			Group: group, DatasetIDs: ids, Question: in.Query, Limit: in.EffectiveLimit(),
		})
		if err != nil {
			return nil, faultOr(err, specconst.DependencyDown)
		}
		for _, item := range items {
			if item.Group == group && contains(ids, item.DatasetID) {
				out = append(out, item)
			}
		}
	}
	return out, nil
}

// datasetIDs 把同组可信资源版本映射为可共同检索的 dataset 标识。
func datasetIDs(bindings []application.Binding, group string) []string {
	out := []string{}
	for _, b := range bindings {
		if b.Group == group {
			out = append(out, b.ResourceID)
		}
	}
	return out
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// project 返回前逐条复核：失效片段只在原候选窗口内按序补位。
func (s *Service) project(ctx context.Context, p application.Principal,
	candidates []application.Candidate, limit int) (knowledge.CitationList, error) {
	out := knowledge.CitationList{Items: []knowledge.Citation{}}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		if !validCandidate(candidate) || seen[candidate.ID] {
			continue
		}
		seen[candidate.ID] = true
		item, err := s.Projection.Project(ctx, p, candidate)
		if err == specconst.NotFound || err == specconst.Forbidden {
			continue
		}
		if err != nil {
			return knowledge.CitationList{}, faultOr(err, specconst.PolicyDown)
		}
		if err = matches(item, candidate); err != nil {
			return knowledge.CitationList{}, err
		}
		out.Items = append(out.Items, item)
		if len(out.Items) == limit {
			break
		}
	}
	return out, nil
}

// validCandidate 拒绝缺精确版本或摘要的索引候选，避免伪造引用进入复核。
func validCandidate(c application.Candidate) bool {
	return knowledge.ValidID(c.ID) && knowledge.ValidID(c.VersionID) &&
		knowledge.ValidDigest(c.Digest) && c.Group != "" &&
		knowledge.ValidID(c.SourceRef) && knowledge.ValidID(c.FragmentRef)
}

// matches 保证投影结果与候选的精确版本和摘要一致，且形状符合对外契约。
func matches(item knowledge.Citation, c application.Candidate) error {
	if err := knowledge.ValidateCitation(item); err != nil {
		return err
	}
	if item.Document.VersionID != c.VersionID || item.Document.Digest != c.Digest ||
		item.SourceRef != c.SourceRef || item.FragmentRef != c.FragmentRef {
		return specconst.NotFound
	}
	return nil
}

// ReadCitation 每次按原引用 ID 在线复核，不读旧缓存、不重新召回或替换版本。
func (s *Service) ReadCitation(ctx context.Context, p application.Principal,
	id string) (knowledge.Citation, error) {
	if !knowledge.ValidID(id) {
		return knowledge.Citation{}, specconst.Invalid
	}
	c, err := s.Projection.Resolve(ctx, p, id)
	if err != nil {
		return knowledge.Citation{}, hideForbidden(faultOr(err, specconst.DependencyDown))
	}
	item, err := s.Projection.Project(ctx, p, c)
	if err != nil {
		return knowledge.Citation{}, hideForbidden(faultOr(err, specconst.PolicyDown))
	}
	if item.ID != id || !validCandidate(c) {
		return knowledge.Citation{}, specconst.NotFound
	}
	if err = matches(item, c); err != nil {
		platform.LogStep(ctx, "citation_recheck", "", specconst.NotFound)
		return knowledge.Citation{}, specconst.NotFound
	}
	platform.LogStep(ctx, "citation_recheck", "", nil)
	return item, nil
}

// hideForbidden 把无权与不可见统一为 404001，不透露隐藏对象存在性。
func hideForbidden(err error) error {
	if err == specconst.Forbidden || err == specconst.NotFound {
		return specconst.NotFound
	}
	return err
}

// faultOr 只接受已登记错误码，未知错误按责任域归入给定兜底码。
func faultOr(err error, fallback specconst.Fault) error {
	var f specconst.Fault
	if errors.As(err, &f) {
		return f
	}
	return fallback
}
