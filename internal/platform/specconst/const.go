// Package specconst 集中声明宿主协议的六位错误码、边界值、时限与响应头名称。
// 业务语义常量只允许在此定义，避免同一阈值散落在多个层次。
package specconst

import (
	"strconv"
	"time"
)

// Fault 是平台统一错误码规范 V1.2 登记的六位整数错误码。
// 同步 HTTP 错误必须满足 floor(code/1000) 等于实际状态码。
type Fault int

// 错误码按实际触发原因分组；不得自行占用未登记编号。
const (
	InvalidFormat   Fault = 400001
	Missing         Fault = 400002
	Invalid         Fault = 400003
	Unauthorized    Fault = 401001
	Expired         Fault = 401002
	Forbidden       Fault = 403001
	NotFound        Fault = 404001
	ConflictState   Fault = 409001
	KeyMismatch     Fault = 409002
	Precondition    Fault = 412001
	RateLimited     Fault = 429002
	Internal        Fault = 500001
	BadUpstream     Fault = 502001
	DatabaseDown    Fault = 503001
	PolicyDown      Fault = 503002
	DependencyDown  Fault = 503003
	CapacityExhaust Fault = 503004
	UpstreamTimeout Fault = 504001
)

// messages 是面向调用方的安全文案，不含栈信息、上游原文或凭据。
var messages = map[Fault]string{
	InvalidFormat: "请求格式或结构错误", Missing: "缺必填参数或请求头",
	Invalid: "参数值不合法", Unauthorized: "未提供有效凭据", Expired: "凭据已过期",
	Forbidden: "当前主体无操作权限", NotFound: "对象不存在或不可见",
	ConflictState: "对象状态不允许操作", KeyMismatch: "同一幂等键对应不同请求",
	Precondition: "条件不匹配", RateLimited: "请求频率超限",
	Internal: "服务内部异常", BadUpstream: "上游响应不符合契约",
	DatabaseDown: "数据库不可用", PolicyDown: "身份或授权依赖不可用",
	DependencyDown: "必需依赖不可用", CapacityExhaust: "服务容量耗尽",
	UpstreamTimeout: "等待上游超时",
}

// Error 让错误码可直接作为 error 在应用层传递，文本同时带错误码与错误描述。
func (f Fault) Error() string { return strconv.Itoa(int(f)) + " " + f.Message() }

// Status 返回该错误码对应的同步 HTTP 状态。
func (f Fault) Status() int { return int(f) / StatusDivisor }

// Message 返回可安全展示的文案，未知码统一收敛为内部异常。
func (f Fault) Message() string {
	if text, ok := messages[f]; ok {
		return text
	}
	return messages[Internal]
}

// 协议边界值：全部来自正式方案、API 附件与公共约定，不在此发明新阈值。
const (
	MaxResourceIDs   = 16
	MaxQueryRunes    = 2000
	DefaultLimit     = 10
	MaxLimit         = 50
	MaxIdentifierLen = 128
	MaxTitleRunes    = 256
	MaxExcerptRunes  = 4096
	MaxJSONDepth     = 6
	MaxContextKinds  = 3
	MaxPageLimit     = 100
	DefaultPageLimit = 50
	MaxIDKeyRunes    = 128
	MaxShortRunes    = 256
	MaxTextRunes     = 4096
	DigestPrefixLen  = 7
	DigestHexLen     = 64
	StatusDivisor    = 1000
)

// 时限与载荷上限：10 秒截止与 64 KiB 请求体为候选起点，分开量测。
const (
	MaxRequestBody           = 64 << 10
	MaxResponseBody          = 64 << 10
	RequestDeadline          = 10 * time.Second
	DefaultRetryAfterSeconds = 1
	TraceIDHexLen            = 32
	SpanIDHexLen             = 16
	W3CVersionHexLen         = 2
	MaxTraceStateLen         = 512
)

// 响应头与请求头名称集中声明，避免各处硬编码字符串。
const (
	HeaderRequestID     = "X-Request-ID"
	HeaderDelegation    = "X-Task-Delegation"
	HeaderTraceParent   = "traceparent"
	HeaderTraceState    = "tracestate"
	HeaderCache         = "Cache-Control"
	HeaderContentType   = "Content-Type"
	HeaderChallenge     = "WWW-Authenticate"
	HeaderRetryAfter    = "Retry-After"
	HeaderAllow         = "Allow"
	HeaderIdempotency   = "Idempotency-Key"
	HeaderIfMatch       = "If-Match"
	HeaderETag          = "ETag"
	HeaderLocation      = "Location"
	HeaderAuthorization = "Authorization"
)

// 固定取值：成功信封、挑战与缓存策略不可由调用方覆盖。
const (
	SuccessCode     = 0
	SuccessMessage  = "success"
	CacheNoStore    = "no-store"
	JSONMediaType   = "application/json"
	BearerPrefix    = "Bearer"
	BearerChallenge = "Bearer"
	PrivatePrefix   = "/internal/v1"
	KnowledgeBase   = "/internal/v1/knowledge/"
	ContextBase     = "/internal/v1/"
	DigestPrefix    = "sha256:"
	EpochUTC        = "1970-01-01T00:00:00Z"
)

// DeadlineLabel 用于日志中标记截止原因，不记录敏感正文。
const DeadlineLabel = "request_deadline_exceeded"
