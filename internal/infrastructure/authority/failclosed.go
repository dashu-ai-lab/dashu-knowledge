// Package authority 提供责任域证据未签认前的失败关闭适配器。
// KN-G1–G5 与 KDB 门禁仍为 GATE_PENDING，本包不代签受众、绑定事实或批准裁决。
package authority

import (
	"context"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// FailClosed 实现全部权威与投影端口；每一项都显式失败，不返回空集合或默认放行。
type FailClosed struct{}

func (FailClosed) Expected(context.Context, application.Principal,
	[]string) ([]application.Binding, error) {
	return nil, specconst.PolicyDown
}

func (FailClosed) PermitSearch(context.Context, application.Principal,
	[]application.Binding) (application.Permit, error) {
	return application.Permit{}, specconst.PolicyDown
}

func (FailClosed) Project(context.Context, application.Principal,
	application.Candidate) (knowledge.Citation, error) {
	return knowledge.Citation{}, specconst.DependencyDown
}

func (FailClosed) Resolve(context.Context, application.Principal,
	string) (application.Candidate, error) {
	return application.Candidate{}, specconst.DependencyDown
}

func (FailClosed) Verify(context.Context, contextapp.Scope, string) error {
	return specconst.Forbidden
}

func (FailClosed) ConsumeApproval(context.Context, contextapp.Scope, string, string) error {
	return specconst.PolicyDown
}

func (FailClosed) VerifySourceRevision(context.Context, contextapp.Scope, string, string) error {
	return specconst.Forbidden
}

func (FailClosed) VerifyBinding(context.Context, contextapp.Scope, string, string, string) error {
	return specconst.Forbidden
}

func (FailClosed) CurrentPolicy(context.Context, contextapp.Scope) (string, string, error) {
	return "", "", specconst.PolicyDown
}

// Facts 只返回显式依赖错误，不聚合其他来源，也不投影为空页。
func (FailClosed) Facts(context.Context, contextapp.Scope) (any, error) {
	return nil, specconst.DependencyDown
}

// Enabled 返回全部类别关闭，供解析用例按配置显式开启。
func Enabled(enable bool) map[string]bool {
	if !enable {
		return map[string]bool{}
	}
	return map[string]bool{
		contextdomain.KindGlossary: true, contextdomain.KindMemory: true,
		contextdomain.KindKnowledge: true,
	}
}
