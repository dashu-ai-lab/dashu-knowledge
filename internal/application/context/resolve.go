package contextapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 解析是只读命令，不产生写入幂等或条件错误，也不返回清单与游标。
const (
	actionContextResolve   = "CONTEXT_RESOLVE"
	actionKnowledgeResolve = "CONTEXT_RESOLVE_KNOWLEDGE"
)

// 逐类在线限权动作由已选中类别映射，未选类别既不验权也不访问其依赖。
var resolveKindActions = map[string]string{
	contextdomain.KindGlossary:  actionGlossaryList,
	contextdomain.KindMemory:    actionMemoryList,
	contextdomain.KindKnowledge: actionKnowledgeResolve,
}

// ResolveAuthority 复核可信委托绑定并给出本次权威策略修订与时效。
type ResolveAuthority interface {
	VerifyBinding(context.Context, Scope, string, string, string) error
	CurrentPolicy(context.Context, Scope) (string, string, error)
}

// KnowledgePort 是同进程应用端口复用的知识检索入口，不允许 HTTP 回环。
type KnowledgePort interface {
	ResolveKnowledge(context.Context, Scope, []contextdomain.Ref, string, int) (
		[]contextdomain.ContextItem, error)
}

// ResolveService 只按启用类别读取对应存储与依赖，不写业务记录。
type ResolveService struct {
	Service   *Service
	Binding   ResolveAuthority
	Knowledge KnowledgePort
	Enabled   map[string]bool
}

// NewResolve 要求全部依赖注入；类别启用表缺省即全部关闭。
func NewResolve(s *Service, binding ResolveAuthority, knowledge KnowledgePort,
	enabled map[string]bool) (*ResolveService, error) {
	if s == nil || binding == nil || knowledge == nil {
		return nil, fmt.Errorf("%w: 解析用例需要权威、知识端口与维护用例", specconst.Internal)
	}
	if enabled == nil {
		enabled = map[string]bool{}
	}
	return &ResolveService{Service: s, Binding: binding, Knowledge: knowledge, Enabled: enabled}, nil
}

// Resolve 按「验权 → 委托绑定 → 类别启用 → 类别隔离解析 → 上限量测」顺序执行。
func (s *ResolveService) Resolve(ctx context.Context, scope Scope,
	in contextdomain.ResolveInput) (out contextdomain.ContextCandidates, err error) {
	defer func() { platform.LogStep(ctx, "context_resolve", actionContextResolve, err) }()
	out = contextdomain.ContextCandidates{Items: []contextdomain.ContextItem{}}
	start := time.Now()
	if err := in.Validate(); err != nil {
		return out, err
	}
	project := ""
	if in.ProjectRef != nil {
		project = *in.ProjectRef
	}
	if err := s.Service.Authority.Verify(ctx, scope, actionContextResolve); err != nil {
		return out, err
	}
	if err := s.Binding.VerifyBinding(ctx, scope, in.ContextKind, in.ContextRef, project); err != nil {
		return out, err
	}
	for _, kind := range in.Kinds {
		if !s.Enabled[kind] {
			return out, specconst.Forbidden
		}
	}
	// 启用集合先整批判定，再按已选类别逐类在线限权，避免部分成功。
	for _, kind := range in.Kinds {
		if err := s.Service.Authority.Verify(ctx, scope, resolveKindActions[kind]); err != nil {
			return out, err
		}
	}
	items, err := s.collect(ctx, scope, in)
	if err != nil {
		return contextdomain.ContextCandidates{}, err
	}
	revision, expires, err := s.Binding.CurrentPolicy(ctx, scope)
	if err != nil {
		return contextdomain.ContextCandidates{}, err
	}
	// 修订与最早期限只取权威结论；格式或修订缺证不得放宽为无期限。
	if revision == "" || !contextdomain.ValidUTC(expires) {
		return contextdomain.ContextCandidates{}, specconst.PolicyDown
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return contextdomain.ContextCandidates{},
			fmt.Errorf("%w: 上下文条目序列化失败", specconst.Internal)
	}
	if err = platform.MeasureLimits(platform.Usage{
		ResponseBytes: len(raw), PerKindItems: perKindMax(items),
		CrossKindItems: len(items), Elapsed: time.Since(start),
	}); err != nil {
		var multi *platform.LimitsError
		if errors.As(err, &multi) {
			return contextdomain.ContextCandidates{}, specconst.Invalid
		}
		return contextdomain.ContextCandidates{}, err
	}
	out.ContextRef, out.Items = in.ContextRef, items
	out.PolicyRevision, out.ExpiresAt = revision, expires
	return out, nil
}

// collect 只调用被选中类别的存储或端口；任一失败即整次失败，不部分成功。
func (s *ResolveService) collect(ctx context.Context, scope Scope,
	in contextdomain.ResolveInput) ([]contextdomain.ContextItem, error) {
	out := []contextdomain.ContextItem{}
	limit := in.EffectiveLimit()
	query := PageQuery{Query: in.Query, Limit: limit, Kind: string(contextdomain.ScopePersonal),
		Ref: in.ContextRef}
	for _, kind := range in.Kinds {
		var items []contextdomain.ContextItem
		var err error
		switch kind {
		case contextdomain.KindGlossary:
			items, err = s.glossaryItems(ctx, scope, query)
		case contextdomain.KindMemory:
			items, err = s.memoryItems(ctx, scope, query)
		case contextdomain.KindKnowledge:
			items, err = s.Knowledge.ResolveKnowledge(ctx, scope, in.ResourceRefs, in.Query, limit)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

// glossaryItems 只读当前有效词项，正文摘要与权威版本摘要分开计算。
func (s *ResolveService) glossaryItems(ctx context.Context, scope Scope,
	q PageQuery) ([]contextdomain.ContextItem, error) {
	entries, err := s.Service.Store.ListGlossary(ctx, scope, q)
	if err != nil {
		return nil, err
	}
	out := make([]contextdomain.ContextItem, 0, len(entries))
	for i, item := range entries {
		if i == q.Limit {
			break
		}
		out = append(out, contextdomain.ContextItem{
			Ref:  refOfEntry(item.EntryID, item.VersionID, item.Digest),
			Kind: contextdomain.KindGlossary, Content: item.Definition,
			ContentDigest: DigestOf([]byte(item.Definition)), Priority: i,
		})
	}
	return out, nil
}

// memoryItems 失效或过期正文不进入候选；content_digest 只覆盖实际返回内容。
func (s *ResolveService) memoryItems(ctx context.Context, scope Scope,
	q PageQuery) ([]contextdomain.ContextItem, error) {
	entries, err := s.Service.Store.ListMemory(ctx, scope, q)
	if err != nil {
		return nil, err
	}
	out := make([]contextdomain.ContextItem, 0, len(entries))
	for i, item := range entries {
		if i == q.Limit || item.Content == "" || item.State != contextdomain.StateActive {
			continue
		}
		out = append(out, contextdomain.ContextItem{
			Ref:  refOfEntry(item.EntryID, item.VersionID, item.Digest),
			Kind: contextdomain.KindMemory, Content: item.Content,
			ContentDigest: DigestOf([]byte(item.Content)), Priority: i,
		})
	}
	return out, nil
}

func refOfEntry(id, version, digest string) contextdomain.Ref {
	return contextdomain.Ref{ID: id, VersionID: version, Digest: digest}
}

// perKindMax 量测类内最大条数，与跨类合计分开统计。
func perKindMax(items []contextdomain.ContextItem) int {
	count := map[string]int{}
	best := 0
	for _, item := range items {
		count[item.Kind]++
		if count[item.Kind] > best {
			best = count[item.Kind]
		}
	}
	return best
}
