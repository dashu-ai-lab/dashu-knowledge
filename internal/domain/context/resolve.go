package contextdomain

import (
	"unicode/utf8"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 上下文类别与委托种类由权威声明，不接受正文自报扩权。
const (
	ContextTask        = "TASK"
	ContextInteractive = "INTERACTIVE"
)

// ResolveInput 是只读解析命令的唯一形状，不接受幂等键或条件写头。
type ResolveInput struct {
	ContextKind  string   `json:"context_kind"`
	ContextRef   string   `json:"context_ref"`
	ProjectRef   *string  `json:"project_ref"`
	Kinds        []string `json:"kinds"`
	ResourceRefs []Ref    `json:"resource_refs"`
	Query        string   `json:"query"`
	Limit        *int     `json:"limit"`
}

// EffectiveLimit 返回每类最终候选上限，省略时取契约默认值。
func (in ResolveInput) EffectiveLimit() int {
	if in.Limit == nil {
		return specconst.DefaultLimit
	}
	return *in.Limit
}

// HasKind 判断某类别是否被显式选中。
func (in ResolveInput) HasKind(kind string) bool {
	for _, item := range in.Kinds {
		if item == kind {
			return true
		}
	}
	return false
}

// Validate 校验类别唯一、资源引用一致性、查询与上限；缺 resource_refs 单列报错。
func (in ResolveInput) Validate() error {
	if in.ContextKind != ContextTask && in.ContextKind != ContextInteractive ||
		!knowledge.ValidID(in.ContextRef) {
		return specconst.Invalid
	}
	if in.ProjectRef != nil && !knowledge.ValidID(*in.ProjectRef) {
		return specconst.Invalid
	}
	if len(in.Kinds) < 1 || len(in.Kinds) > specconst.MaxContextKinds {
		return specconst.Invalid
	}
	seen := map[string]bool{}
	for _, kind := range in.Kinds {
		if kind != KindGlossary && kind != KindMemory && kind != KindKnowledge || seen[kind] {
			return specconst.Invalid
		}
		seen[kind] = true
	}
	if in.ResourceRefs == nil {
		return specconst.Missing
	}
	if err := in.validateRefs(); err != nil {
		return err
	}
	if utf8.RuneCountInString(in.Query) < 1 || utf8.RuneCountInString(in.Query) > specconst.MaxQueryRunes {
		return specconst.Invalid
	}
	if in.Limit != nil && (*in.Limit < 1 || *in.Limit > specconst.MaxLimit) {
		return specconst.Invalid
	}
	return nil
}

// validateRefs 含 KNOWLEDGE 时须 1–16 个唯一精确引用，否则必须为空数组。
func (in ResolveInput) validateRefs() error {
	if !in.HasKind(KindKnowledge) {
		if len(in.ResourceRefs) != 0 {
			return specconst.Invalid
		}
		return nil
	}
	if len(in.ResourceRefs) < 1 || len(in.ResourceRefs) > specconst.MaxResourceIDs {
		return specconst.Invalid
	}
	seen := map[string]bool{}
	for _, ref := range in.ResourceRefs {
		if !ValidRef(ref) || seen[ref.ID] {
			return specconst.Invalid
		}
		seen[ref.ID] = true
	}
	return nil
}
