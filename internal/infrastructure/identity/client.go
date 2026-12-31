// Package identity 实现 Identity 服务验真的直接 HTTP 适配器。
// 受众、动作与委托承载值由配置和调用方给出，未登记值一律失败关闭。
package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 验真路径与出站时限是候选接入坐标，实际受众与动作仍待 KN-G1 联签。
const (
	verifyPath      = "/internal/v1/identity/verifications"
	outboundTimeout = 3 * time.Second
)

// Client 以 HTTPS 直接调用 Identity；不持有桌面令牌或厂商长期凭据。
type Client struct {
	BaseURL  string
	Audience string
	HTTP     *http.Client
}

// verifyRequest 是发给 Identity 的最小验真输入，不含请求正文或提示词。
type verifyRequest struct {
	Bearer     string `json:"bearer"`
	Delegation string `json:"delegation,omitempty"`
	Audience   string `json:"audience"`
	Action     string `json:"action"`
}

// verifyResponse 只接收权威主体的稳定标识与委托裁决，不接受自报字段。
type verifyResponse struct {
	TenantID          string `json:"tenant_id"`
	Environment       string `json:"environment"`
	Client            string `json:"client"`
	Subject           string `json:"subject"`
	Project           string `json:"project"`
	EmployeeDelegated bool   `json:"employee_delegated"`
	RequiresEmployee  bool   `json:"requires_employee"`
	EquivalentBinding bool   `json:"equivalent_binding"`
	Expired           bool   `json:"expired"`
}

// New 构造验真适配器；基址与受众必须显式登记，不接受演示值。
func New(baseURL, audience string) (*Client, error) {
	if !strings.HasPrefix(baseURL, "https://") || audience == "" {
		return nil, fmt.Errorf("%w: Identity 基址或宿主受众未登记", specconst.Internal)
	}
	return &Client{BaseURL: strings.TrimSuffix(baseURL, "/"), Audience: audience,
		HTTP: &http.Client{Timeout: outboundTimeout}}, nil
}

// Authenticate 在线核验凭据与适用委托，并按责任把上游故障映射为登记错误码。
func (c *Client) Authenticate(ctx context.Context, cred application.Credentials) (application.Principal, error) {
	if cred.Bearer == "" || cred.Action == "" {
		return application.Principal{}, specconst.Unauthorized
	}
	body, err := json.Marshal(verifyRequest{
		Bearer: cred.Bearer, Delegation: cred.Delegation, Audience: c.Audience, Action: cred.Action,
	})
	if err != nil {
		return application.Principal{}, specconst.Internal
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+verifyPath, bytes.NewReader(body))
	if err != nil {
		return application.Principal{}, specconst.PolicyDown
	}
	req.Header.Set(specconst.HeaderContentType, specconst.JSONMediaType)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return application.Principal{}, mapOutboundError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return application.Principal{}, mapStatus(resp.StatusCode)
	}
	var out verifyResponse
	if err = json.NewDecoder(io.LimitReader(resp.Body, specconst.MaxRequestBody)).Decode(&out); err != nil {
		return application.Principal{}, specconst.BadUpstream
	}
	return c.principal(cred, out)
}

// principal 复核权威主体形状与委托条件：等效可信绑定可省委托头。
func (c *Client) principal(cred application.Credentials, out verifyResponse) (application.Principal, error) {
	if out.Expired {
		return application.Principal{}, specconst.Expired
	}
	if out.RequiresEmployee && cred.Delegation == "" && !out.EquivalentBinding {
		return application.Principal{}, specconst.Forbidden
	}
	p := application.Principal{
		Tenant: out.TenantID, Environment: out.Environment, Client: out.Client,
		Subject: out.Subject, Project: out.Project, EmployeeDelegated: out.EmployeeDelegated,
	}
	if !knowledge.ValidID(p.Tenant) || !knowledge.ValidID(p.Environment) ||
		!knowledge.ValidID(p.Client) || !knowledge.ValidID(p.Subject) ||
		p.Project != "" && !knowledge.ValidID(p.Project) {
		return application.Principal{}, specconst.BadUpstream
	}
	return p, nil
}

// mapStatus 不回显上游原文；401 细分以确证过期为准。
func mapStatus(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return specconst.Unauthorized
	case http.StatusForbidden:
		return specconst.Forbidden
	case http.StatusBadGateway:
		return specconst.BadUpstream
	case http.StatusGatewayTimeout:
		return specconst.UpstreamTimeout
	default:
		return specconst.PolicyDown
	}
}

// mapOutboundError 区分上下文超时与身份权威不可用，不外传网络细节。
func mapOutboundError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) ||
		errors.Is(err, context.DeadlineExceeded) {
		return specconst.UpstreamTimeout
	}
	return specconst.PolicyDown
}
