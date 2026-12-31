// Package authority 的 production 分面把可信权威事实经在线窄端口注入用例。
// 路径与报文均为候选接入坐标，KN-G1/KN-G2 待联签，不写成已冻结线规或已签发值。
package authority

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 候选接入坐标由责任域给出首份交付物；每项只承载一类权威事实，不合并判权。
const (
	pathBindings       = "/internal/v1/knowledge/bindings:resolve"
	pathPermits        = "/internal/v1/knowledge/permits:search"
	pathProject        = "/internal/v1/knowledge/citations:project"
	pathCitation       = "/internal/v1/knowledge/citations:resolve"
	pathVerify         = "/internal/v1/knowledge/authority:verify"
	pathApproval       = "/internal/v1/knowledge/approvals:consume"
	pathSourceRevision = "/internal/v1/knowledge/source-revisions:verify"
	pathBindingVerify  = "/internal/v1/knowledge/bindings:verify"
	pathPolicy         = "/internal/v1/knowledge/policies:current"
	pathFacts          = "/internal/v1/knowledge/material-facts"
	outboundTimeout    = 3 * time.Second
)

// reply 是上游三字段信封的最小投影，只取 data 交给窄端口复核。
type reply struct {
	Code int             `json:"code"`
	Data json.RawMessage `json:"data"`
}

// Client 只持有可注入的权威基址与 HTTP 客户端，不保存凭据或业务正文副本。
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// Ports 是按信任边界分开的窄端口集合，由组合根逐项注入、不跨域合并权威。
type Ports struct {
	Bindings  *Bindings
	Permits   *Permits
	Citations *Citations
	Policy    *Policy
	Materials *Materials
}

// New 要求绝对 https 基址；未登记坐标即失败，不回落演示权威。
func New(baseURL string) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" {
		return nil, fmt.Errorf("%w: 权威基址未登记", specconst.Internal)
	}
	return &Client{BaseURL: u.String(), HTTP: &http.Client{Timeout: outboundTimeout}}, nil
}

// NewPorts 一次构造全部窄端口，缺任一适配器都不允许进入生产装配。
func NewPorts(baseURL string) (*Ports, error) {
	c, err := New(baseURL)
	if err != nil {
		return nil, err
	}
	return &Ports{Bindings: &Bindings{Client: c}, Permits: &Permits{Client: c},
		Citations: &Citations{Client: c}, Policy: &Policy{Client: c},
		Materials: &Materials{Client: c}}, nil
}

// call 只发送最小输入并严格解码 data；上游原文、密钥与错误栈不外传。
func (c *Client) call(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return specconst.Internal
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return specconst.DependencyDown
	}
	req.Header.Set(specconst.HeaderContentType, specconst.JSONMediaType)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return mapOutboundError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return mapStatus(resp.StatusCode)
	}
	var wrapped reply
	if err = json.NewDecoder(io.LimitReader(resp.Body, specconst.MaxRequestBody)).Decode(&wrapped); err != nil ||
		wrapped.Code != specconst.SuccessCode || len(wrapped.Data) == 0 {
		return specconst.BadUpstream
	}
	return decodeData(wrapped.Data, out)
}

// decodeData 拒绝重复键、null 与未知字段；不符契约按上游错误收敛，不伪造空事实。
func decodeData(raw json.RawMessage, target any) error {
	if err := platform.ScanShape(json.NewDecoder(bytes.NewReader(raw)), 0); err != nil {
		return specconst.BadUpstream
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return specconst.BadUpstream
	}
	return nil
}

// mapStatus 按责任映射上游状态，不把权威故障降级为无权限或合法空。
func mapStatus(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return specconst.Unauthorized
	case http.StatusForbidden:
		return specconst.Forbidden
	case http.StatusNotFound:
		return specconst.NotFound
	case http.StatusBadRequest:
		return specconst.Invalid
	case http.StatusServiceUnavailable:
		return specconst.PolicyDown
	case http.StatusBadGateway:
		return specconst.BadUpstream
	case http.StatusGatewayTimeout:
		return specconst.UpstreamTimeout
	default:
		return specconst.DependencyDown
	}
}

// mapOutboundError 区分上下文超时与必需依赖不可用。
func mapOutboundError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return specconst.UpstreamTimeout
	}
	return specconst.DependencyDown
}
