package contextdomain

import (
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// GlossaryCreate 是词库创建请求；synonyms 为可选数组但元素必须合法。
type GlossaryCreate struct {
	ScopeKind   ScopeKind `json:"scope_kind"`
	ScopeRef    string    `json:"scope_ref"`
	Language    string    `json:"language"`
	Term        string    `json:"term"`
	Definition  string    `json:"definition"`
	Synonyms    []string  `json:"synonyms"`
	SourceRef   Ref       `json:"source_ref"`
	ApprovalRef string    `json:"approval_ref"`
}

// GlossaryPatch 内容修改与单独失效互斥；仅批准字段不算业务变更。
type GlossaryPatch struct {
	Definition  *string   `json:"definition"`
	Synonyms    *[]string `json:"synonyms"`
	SourceRef   *Ref      `json:"source_ref"`
	State       string    `json:"state"`
	ApprovalRef string    `json:"approval_ref"`
}

// MemoryCreate 内容引用与内联短文本恰选其一，来源规则单独复核。
type MemoryCreate struct {
	ScopeKind    ScopeKind `json:"scope_kind"`
	ScopeRef     string    `json:"scope_ref"`
	SourceRef    *Ref      `json:"source_ref"`
	ContentRef   *Ref      `json:"content_ref"`
	Content      *string   `json:"content"`
	Confidence   string    `json:"confidence"`
	ExpiresAt    string    `json:"expires_at"`
	ApprovalRef  string    `json:"approval_ref"`
	EmployeeSelf bool      `json:"-"`
}

// MemoryCorrection 沿用原范围、期限与置信度，只接受新内容与来源。
type MemoryCorrection struct {
	ContentRef  *Ref    `json:"content_ref"`
	Content     *string `json:"content"`
	SourceRef   *Ref    `json:"source_ref"`
	Reason      string  `json:"reason"`
	ApprovalRef string  `json:"approval_ref"`
}

// MemoryInvalidation 普通支须批准或强条件，可信源支只接受权威事件坐标。
type MemoryInvalidation struct {
	Reason        string `json:"reason"`
	ApprovalRef   string `json:"approval_ref"`
	SourceEventID string `json:"source_event_id"`
	FromAuthority bool   `json:"-"`
}

// Validate 校验词库创建的必填、范围、语言、词项、正文与来源。
func (in GlossaryCreate) Validate() error {
	if err := ValidateScope(in.ScopeKind, in.ScopeRef); err != nil {
		return err
	}
	if !ValidShort(in.Language) || !ValidShort(in.Term) || !ValidText(in.Definition) {
		return specconst.Invalid
	}
	if !ValidRef(in.SourceRef) || NormalizeTerm(in.Term) == "" {
		return specconst.Invalid
	}
	for _, item := range in.Synonyms {
		if !ValidShort(item) {
			return specconst.Invalid
		}
	}
	return ValidateApproval(in.ScopeKind, in.ApprovalRef)
}

// IsInvalidation 表示单独失效分支，不得与内容字段混改。
func (in GlossaryPatch) IsInvalidation() bool { return in.State == StateInvalidated }

// Validate 拒绝内容/失效混改、空改动与非法来源，仅批准字段不算业务变更。
func (in GlossaryPatch) Validate() error {
	content := in.Definition != nil || in.Synonyms != nil || in.SourceRef != nil
	if in.State != "" && in.State != StateInvalidated || in.IsInvalidation() && content ||
		!in.IsInvalidation() && !content {
		return specconst.Invalid
	}
	if in.Definition != nil && !ValidText(*in.Definition) ||
		in.SourceRef != nil && !ValidRef(*in.SourceRef) {
		return specconst.Invalid
	}
	if in.Synonyms != nil {
		for _, item := range *in.Synonyms {
			if !ValidShort(item) {
				return specconst.Invalid
			}
		}
	}
	return nil
}

// Validate 校验恰一内容、置信度、期限与来源条件，不因内联文本免除来源。
func (in MemoryCreate) Validate() error {
	if err := ValidateScope(in.ScopeKind, in.ScopeRef); err != nil {
		return err
	}
	if (in.ContentRef == nil) == (in.Content == nil) {
		return specconst.Invalid
	}
	if in.Content != nil && !ValidText(*in.Content) || in.ContentRef != nil && !ValidRef(*in.ContentRef) {
		return specconst.Invalid
	}
	if !ValidConfidence(in.Confidence) || !ValidUTC(in.ExpiresAt) {
		return specconst.Invalid
	}
	if in.SourceRef == nil && (in.ContentRef != nil || !in.EmployeeSelf) {
		return specconst.Invalid
	}
	if in.SourceRef != nil && !ValidRef(*in.SourceRef) {
		return specconst.Invalid
	}
	return ValidateApproval(in.ScopeKind, in.ApprovalRef)
}

// Validate 纠正内容与来源规则与创建一致，理由必填。
func (in MemoryCorrection) Validate() error {
	if (in.ContentRef == nil) == (in.Content == nil) || !ValidText(in.Reason) {
		return specconst.Invalid
	}
	if in.Content != nil && !ValidText(*in.Content) || in.ContentRef != nil && !ValidRef(*in.ContentRef) {
		return specconst.Invalid
	}
	if in.ContentRef != nil && in.SourceRef == nil {
		return specconst.Invalid
	}
	if in.SourceRef != nil && !ValidRef(*in.SourceRef) {
		return specconst.Invalid
	}
	return nil
}

// Validate 普通失效走批准条件，可信源失效走独立事件分支且不得自报。
func (in MemoryInvalidation) Validate() error {
	if !ValidText(in.Reason) {
		return specconst.Invalid
	}
	if in.FromAuthority {
		return ValidateSourceEvent(in.SourceEventID, true)
	}
	if in.SourceEventID != "" {
		return specconst.Forbidden
	}
	if in.ApprovalRef != "" && !knowledge.ValidID(in.ApprovalRef) {
		return specconst.Invalid
	}
	return nil
}
