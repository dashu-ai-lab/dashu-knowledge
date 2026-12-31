package authority

import (
	"context"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 权威侧线规只在本包内作最小投影，不进入领域规则或对外契约。
type bindingWire struct {
	ResourceID string `json:"resource_id"`
	VersionID  string `json:"version_id"`
	Digest     string `json:"digest"`
	Group      string `json:"group"`
}

type bindingsReply struct {
	Bindings []bindingWire `json:"bindings"`
}

type permitWire struct {
	Allowed         bool     `json:"allowed"`
	RequireEmployee bool     `json:"require_employee"`
	Verifiable      bool     `json:"verifiable"`
	Incompatible    bool     `json:"incompatible"`
	Documents       []string `json:"documents"`
	Groups          []string `json:"groups"`
	PolicyRevision  string   `json:"policy_revision"`
}

type documentWire struct {
	ID        string `json:"id"`
	VersionID string `json:"version_id"`
	Digest    string `json:"digest"`
}

type citationWire struct {
	ID          string       `json:"id"`
	Document    documentWire `json:"document"`
	Title       string       `json:"title"`
	Excerpt     string       `json:"excerpt"`
	SourceRef   string       `json:"source_ref"`
	FragmentRef string       `json:"fragment_ref"`
	Position    string       `json:"position"`
	UpdatedAt   string       `json:"updated_at"`
}

type citationReply struct {
	Citation citationWire `json:"citation"`
}

type candidateWire struct {
	ID          string `json:"id"`
	VersionID   string `json:"version_id"`
	Digest      string `json:"digest"`
	Group       string `json:"group"`
	SourceRef   string `json:"source_ref"`
	FragmentRef string `json:"fragment_ref"`
	DatasetID   string `json:"dataset_id"`
}

type candidateReply struct {
	Candidate candidateWire `json:"candidate"`
}

// Bindings 只从可信执行上下文取得预期版本，不接受请求自报充当版本凭证。
type Bindings struct{ Client *Client }

// Expected 核对绑定覆盖与形状；缺证或错形一律显式失败，不返回空集合。
func (b Bindings) Expected(ctx context.Context, p application.Principal,
	ids []string) ([]application.Binding, error) {
	var out bindingsReply
	in := struct {
		Principal   application.Principal `json:"principal"`
		ResourceIDs []string              `json:"resource_ids"`
	}{Principal: p, ResourceIDs: ids}
	if err := b.Client.call(ctx, pathBindings, in, &out); err != nil {
		return nil, err
	}
	bindings := make([]application.Binding, 0, len(out.Bindings))
	seen := map[string]bool{}
	for _, item := range out.Bindings {
		if !knowledge.ValidID(item.ResourceID) || !knowledge.ValidID(item.VersionID) ||
			!knowledge.ValidDigest(item.Digest) || item.Group == "" || seen[item.ResourceID] {
			return nil, specconst.PolicyDown
		}
		seen[item.ResourceID] = true
		bindings = append(bindings, application.Binding{
			ResourceID: item.ResourceID, VersionID: item.VersionID,
			Digest: item.Digest, Group: item.Group,
		})
	}
	for _, id := range ids {
		if !seen[id] {
			return nil, specconst.PolicyDown
		}
	}
	return bindings, nil
}

// Permits 只承载源 ACL、可见性、授权文档集合与组合资格的当前裁决。
type Permits struct{ Client *Client }

// PermitSearch 要求权威策略修订非空；能力不可核与不兼容由用例按登记码区分。
func (p Permits) PermitSearch(ctx context.Context, principal application.Principal,
	bindings []application.Binding) (application.Permit, error) {
	var out permitWire
	in := struct {
		Principal application.Principal `json:"principal"`
		Bindings  []bindingWire         `json:"bindings"`
	}{Principal: principal, Bindings: wiresOf(bindings)}
	if err := p.Client.call(ctx, pathPermits, in, &out); err != nil {
		return application.Permit{}, err
	}
	if out.PolicyRevision == "" {
		return application.Permit{}, specconst.PolicyDown
	}
	return application.Permit{Allowed: out.Allowed, RequireEmployee: out.RequireEmployee,
		Verifiable: out.Verifiable, Incompatible: out.Incompatible, Documents: out.Documents,
		Groups: out.Groups, PolicyRevision: out.PolicyRevision}, nil
}

// wiresOf 把可信绑定投影为权威侧可判定的最小字段集。
func wiresOf(bindings []application.Binding) []bindingWire {
	out := make([]bindingWire, 0, len(bindings))
	for _, b := range bindings {
		out = append(out, bindingWire{ResourceID: b.ResourceID, VersionID: b.VersionID,
			Digest: b.Digest, Group: b.Group})
	}
	return out
}

// Citations 每次按当前主体、精确版本与摘要复核，不读旧摘录或缓存。
type Citations struct{ Client *Client }

// Project 只返回与候选精确版本、摘要一致的引用；错版即不可见。
func (c Citations) Project(ctx context.Context, p application.Principal,
	candidate application.Candidate) (knowledge.Citation, error) {
	var out citationReply
	in := struct {
		Principal application.Principal `json:"principal"`
		Candidate candidateWire         `json:"candidate"`
	}{Principal: p, Candidate: wireOf(candidate)}
	if err := c.Client.call(ctx, pathProject, in, &out); err != nil {
		return knowledge.Citation{}, err
	}
	item := citationOf(out.Citation)
	if err := knowledge.ValidateCitation(item); err != nil {
		return knowledge.Citation{}, err
	}
	if item.ID != candidate.ID || item.Document.VersionID != candidate.VersionID ||
		item.Document.Digest != candidate.Digest || item.SourceRef != candidate.SourceRef ||
		item.FragmentRef != candidate.FragmentRef {
		return knowledge.Citation{}, specconst.NotFound
	}
	return item, nil
}

// Resolve 按引用 ID 解析锁定文档版本、摘要与来源，不重新召回或替换当前版。
func (c Citations) Resolve(ctx context.Context, p application.Principal,
	id string) (application.Candidate, error) {
	var out candidateReply
	in := struct {
		Principal  application.Principal `json:"principal"`
		CitationID string                `json:"citation_id"`
	}{Principal: p, CitationID: id}
	if err := c.Client.call(ctx, pathCitation, in, &out); err != nil {
		return application.Candidate{}, err
	}
	item := out.Candidate
	if item.ID != id || !knowledge.ValidID(item.ID) || !knowledge.ValidID(item.VersionID) ||
		!knowledge.ValidDigest(item.Digest) || item.Group == "" ||
		!knowledge.ValidID(item.SourceRef) || !knowledge.ValidID(item.FragmentRef) ||
		!knowledge.ValidID(item.DatasetID) {
		return application.Candidate{}, specconst.BadUpstream
	}
	return application.Candidate{ID: item.ID, VersionID: item.VersionID, Digest: item.Digest,
		Group: item.Group, SourceRef: item.SourceRef, FragmentRef: item.FragmentRef,
		DatasetID: item.DatasetID}, nil
}

// citationOf 把权威投影映射为对外引用契约，不补造字段或默认值。
func citationOf(w citationWire) knowledge.Citation {
	return knowledge.Citation{ID: w.ID, Document: knowledge.DocumentVersion{
		ID: w.Document.ID, VersionID: w.Document.VersionID, Digest: w.Document.Digest,
	}, Title: w.Title, Excerpt: w.Excerpt, SourceRef: w.SourceRef,
		FragmentRef: w.FragmentRef, Position: w.Position, UpdatedAt: w.UpdatedAt}
}

// wireOf 把未信任候选投影为权威复核输入，不携带标题、片段或正文。
func wireOf(c application.Candidate) candidateWire {
	return candidateWire{ID: c.ID, VersionID: c.VersionID, Digest: c.Digest,
		Group: c.Group, SourceRef: c.SourceRef, FragmentRef: c.FragmentRef, DatasetID: c.DatasetID}
}
