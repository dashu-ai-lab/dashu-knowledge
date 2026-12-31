package platform

import (
	"strings"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 候选上限类别：请求/响应字节、类内/跨类条数与截止时间分别量测。
// 同时命中的顺序尚未联签，因此不预设优先级，也不静默裁剪必需材料。
const (
	HitRequestBody  = "request_bytes"
	HitResponseBody = "response_bytes"
	HitPerKind      = "per_kind_items"
	HitCrossKind    = "cross_kind_items"
	HitDeadline     = "deadline"
)

// Usage 是一次解析中各上限的实际量测值，不含提示词、摘录或凭据。
type Usage struct {
	RequestBytes   int
	ResponseBytes  int
	PerKindItems   int
	CrossKindItems int
	Elapsed        time.Duration
}

// LimitsError 显式列出同时命中的上限类别，并携带登记错误码，供诊断而不暴露业务正文。
type LimitsError struct {
	Code Fault
	Hits []string
}

// Error 返回错误码加错误描述，描述只列命中类别，不拼接请求正文。
func (e *LimitsError) Error() string {
	return e.Code.Error() + "：多项候选上限同时命中：" + strings.Join(e.Hits, ",")
}

// Unwrap 让统一错误映射能提取错误码，避免多重命中被误判为内部异常。
func (e *LimitsError) Unwrap() error { return e.Code }

// MeasureLimits 分开量测各候选上限：命中即返回明确错误，不丢弃必需项。
// 单一命中按对应原因拒绝；多重命中返回带错误码的 LimitsError，由 Unwrap 提供码。
func MeasureLimits(u Usage) error {
	hits := make([]string, 0, 5)
	if u.RequestBytes > specconst.MaxRequestBody {
		hits = append(hits, HitRequestBody)
	}
	if u.ResponseBytes > specconst.MaxResponseBody {
		hits = append(hits, HitResponseBody)
	}
	if u.PerKindItems > specconst.MaxLimit {
		hits = append(hits, HitPerKind)
	}
	if u.CrossKindItems > specconst.MaxLimit*specconst.MaxContextKinds {
		hits = append(hits, HitCrossKind)
	}
	if u.Elapsed > specconst.RequestDeadline {
		hits = append(hits, HitDeadline)
	}
	if len(hits) > 1 {
		return &LimitsError{Code: specconst.Invalid, Hits: hits}
	}
	if len(hits) == 1 {
		return specconst.Invalid
	}
	return nil
}
