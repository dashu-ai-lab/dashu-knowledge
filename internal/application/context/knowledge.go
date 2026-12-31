package contextapp

import (
	"context"
	"fmt"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// CitationSource 是与知识访问用例共享的应用层检索端口，不经 HTTP 回环。
type CitationSource interface {
	Retrieve(context.Context, application.Principal, knowledge.RetrievalInput) (
		knowledge.CitationList, error)
}

// KnowledgeBridge 复用知识访问的限权与精确复核规则，只把引用映射为上下文候选。
type KnowledgeBridge struct{ Source CitationSource }

// NewKnowledgeBridge 要求检索用例由组合根注入，避免复制第二套限权逻辑。
func NewKnowledgeBridge(src CitationSource) (*KnowledgeBridge, error) {
	if src == nil {
		return nil, fmt.Errorf("%w: 知识候选需要注入检索用例", specconst.Internal)
	}
	return &KnowledgeBridge{Source: src}, nil
}

// ResolveKnowledge 按可信引用构造检索输入，返回带 citation_id 的候选。
func (b *KnowledgeBridge) ResolveKnowledge(ctx context.Context, scope Scope,
	refs []contextdomain.Ref, query string, limit int) ([]contextdomain.ContextItem, error) {
	ids := make([]string, 0, len(refs))
	byID := map[string]contextdomain.Ref{}
	for _, ref := range refs {
		if !contextdomain.ValidRef(ref) || byID[ref.ID].ID != "" {
			return nil, specconst.Invalid
		}
		byID[ref.ID] = ref
		ids = append(ids, ref.ID)
	}
	out, err := b.Source.Retrieve(ctx, application.Principal{
		Tenant: scope.Tenant, Environment: scope.Environment, Client: "context",
		Subject: scope.Actor, Project: scope.Project,
	}, knowledge.RetrievalInput{ResourceIDs: ids, Query: query, Limit: &limit})
	if err != nil {
		return nil, err
	}
	items := make([]contextdomain.ContextItem, 0, len(out.Items))
	for i, citation := range out.Items {
		trusted, ok := byID[citation.Document.ID]
		contentDigest := DigestOf([]byte(citation.Excerpt))
		// 缺可信绑定、错版或摘要互换一律阻断，不以相同版本推断正文相同。
		if !ok || trusted.VersionID != citation.Document.VersionID ||
			trusted.Digest != citation.Document.Digest || citation.ID == "" ||
			contentDigest == citation.Document.Digest {
			return nil, specconst.NotFound
		}
		items = append(items, contextdomain.ContextItem{
			Ref:  refOfEntry(trusted.ID, trusted.VersionID, trusted.Digest),
			Kind: contextdomain.KindKnowledge, Content: citation.Excerpt,
			ContentDigest: contentDigest, CitationID: citation.ID, Priority: i,
		})
	}
	return items, nil
}
