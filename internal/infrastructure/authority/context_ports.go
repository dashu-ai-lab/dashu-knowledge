package authority

import (
	"context"

	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 权威侧裁决只回布尔或最小稳定引用，不回正文、令牌或清单。
type decisionReply struct {
	Allowed  bool `json:"allowed"`
	Verified bool `json:"verified"`
	Consumed bool `json:"consumed"`
}

type policyReply struct {
	PolicyRevision string `json:"policy_revision"`
	ExpiresAt      string `json:"expires_at"`
}

type factWire struct {
	Ref    string `json:"ref"`
	Kind   string `json:"kind"`
	Digest string `json:"digest"`
}

type factsReply struct {
	Items []factWire `json:"items"`
}

type scopeWire struct {
	Environment string `json:"environment"`
	Tenant      string `json:"tenant"`
	Actor       string `json:"actor"`
	Project     string `json:"project"`
}

// Policy 承载在线验权、批准绑定、源修订、委托绑定与当前策略五类事实。
// 每类事实各有独立候选坐标，互不代判、不缓存正向许可。
type Policy struct{ Client *Client }

// Verify 按当前作用域与动作在线验权，不接受正文或自报头扩权。
func (p Policy) Verify(ctx context.Context, scope contextapp.Scope, operation string) error {
	var out decisionReply
	in := struct {
		Scope     scopeWire `json:"scope"`
		Operation string    `json:"operation"`
	}{Scope: wireOfScope(scope), Operation: operation}
	if err := p.Client.call(ctx, pathVerify, in, &out); err != nil {
		return err
	}
	if !out.Allowed {
		return specconst.Forbidden
	}
	return nil
}

// ConsumeApproval 核验批准绑定；消费未知只按原键查证，不重复消费。
func (p Policy) ConsumeApproval(ctx context.Context, scope contextapp.Scope, ref, digest string) error {
	var out decisionReply
	in := struct {
		Scope       scopeWire `json:"scope"`
		ApprovalRef string    `json:"approval_ref"`
		InputDigest string    `json:"input_digest"`
	}{Scope: wireOfScope(scope), ApprovalRef: ref, InputDigest: digest}
	if err := p.Client.call(ctx, pathApproval, in, &out); err != nil {
		return err
	}
	if !out.Consumed {
		return specconst.PolicyDown
	}
	return nil
}

// VerifySourceRevision 只接受实际源权威提供且与目标条目相关的可证源修订。
func (p Policy) VerifySourceRevision(ctx context.Context, scope contextapp.Scope,
	eventID, revision string) error {
	var out decisionReply
	in := struct {
		Scope         scopeWire `json:"scope"`
		SourceEventID string    `json:"source_event_id"`
		Revision      string    `json:"revision"`
	}{Scope: wireOfScope(scope), SourceEventID: eventID, Revision: revision}
	if err := p.Client.call(ctx, pathSourceRevision, in, &out); err != nil {
		return err
	}
	if !out.Verified {
		return specconst.Forbidden
	}
	return nil
}

// VerifyBinding 让 context_ref 仅匹配可信委托所指对象，不信任自报绑定。
func (p Policy) VerifyBinding(ctx context.Context, scope contextapp.Scope,
	kind, ref, project string) error {
	var out decisionReply
	in := struct {
		Scope       scopeWire `json:"scope"`
		ContextKind string    `json:"context_kind"`
		ContextRef  string    `json:"context_ref"`
		Project     string    `json:"project"`
	}{Scope: wireOfScope(scope), ContextKind: kind, ContextRef: ref, Project: project}
	if err := p.Client.call(ctx, pathBindingVerify, in, &out); err != nil {
		return err
	}
	if !out.Verified {
		return specconst.Forbidden
	}
	return nil
}

// CurrentPolicy 给出本次权威策略修订与不晚于最早期限的时效，缺证即失败。
func (p Policy) CurrentPolicy(ctx context.Context, scope contextapp.Scope) (string, string, error) {
	var out policyReply
	in := struct {
		Scope scopeWire `json:"scope"`
	}{Scope: wireOfScope(scope)}
	if err := p.Client.call(ctx, pathPolicy, in, &out); err != nil {
		return "", "", err
	}
	if out.PolicyRevision == "" || out.ExpiresAt == "" {
		return "", "", specconst.PolicyDown
	}
	return out.PolicyRevision, out.ExpiresAt, nil
}

// Materials 只提供本域可证材料事实，不聚合其他来源、不投影为空页。
type Materials struct{ Client *Client }

// Facts 缺事实或权威故障时显式失败，不返回本域之外的候选或空成功。
func (m Materials) Facts(ctx context.Context, scope contextapp.Scope) (any, error) {
	var out factsReply
	in := struct {
		Scope scopeWire `json:"scope"`
	}{Scope: wireOfScope(scope)}
	if err := m.Client.call(ctx, pathFacts, in, &out); err != nil {
		return nil, err
	}
	if len(out.Items) == 0 {
		return nil, specconst.DependencyDown
	}
	return out, nil
}

// wireOfScope 把认证结果派生的可信作用域投影给权威侧，不引入新字段。
func wireOfScope(s contextapp.Scope) scopeWire {
	return scopeWire{Environment: s.Environment, Tenant: s.Tenant, Actor: s.Actor, Project: s.Project}
}
