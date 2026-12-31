package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
var tracePattern = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$`)
var traceStatePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_*/.-]*=[!-~]+(,[a-z0-9][a-z0-9_*/.-]*=[!-~]+)*$`)

// HandlerFunc 是业务处理器：只返回错误码语义，不自行写响应头。
type HandlerFunc func(http.ResponseWriter, *http.Request) error

// Trace 是可信链路内的技术追踪坐标；Rebuilt 表示上游上下文不可信或缺失。
type Trace struct {
	TraceID    string
	SpanID     string
	TraceState string
	Rebuilt    bool
}

// ResolveRequestID 校验可信入口请求号：缺失、重复或非法一律生成新号。
// 生成失败属于服务内部异常，绝不使用可预测的占位值。
func ResolveRequestID(r *http.Request) (string, error) {
	values := r.Header.Values(specconst.HeaderRequestID)
	if len(values) == 1 && len(values[0]) <= specconst.MaxIdentifierLen &&
		requestIDPattern.MatchString(values[0]) {
		return values[0], nil
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", specconst.Internal
	}
	return hex.EncodeToString(raw[:]), nil
}

// ResolveTrace 按 W3C 信任策略接续 traceparent；无效或缺失时重建。
// tracestate 只在可信父链保留，不用于身份、授权或幂等判定。
func ResolveTrace(r *http.Request) Trace {
	parts := tracePattern.FindStringSubmatch(r.Header.Get(specconst.HeaderTraceParent))
	if parts != nil && parts[1] != strings.Repeat("0", specconst.TraceIDHexLen) &&
		parts[2] != strings.Repeat("0", specconst.SpanIDHexLen) {
		return Trace{TraceID: parts[1], SpanID: NewSpanID(),
			TraceState: trustedTraceState(r.Header.Values(specconst.HeaderTraceState))}
	}
	return Trace{TraceID: NewTraceID(), SpanID: NewSpanID(), Rebuilt: true}
}

// trustedTraceState 只保留单个合规的 W3C 列表；重建或非法规格一律丢弃。
func trustedTraceState(values []string) string {
	if len(values) != 1 || len(values[0]) > specconst.MaxTraceStateLen ||
		!traceStatePattern.MatchString(values[0]) {
		return ""
	}
	return values[0]
}

// NewTraceID 生成 32 位小写十六进制技术追踪标识。
func NewTraceID() string { return randomHex(16) }

// NewSpanID 生成 16 位小写十六进制工作单元标识。
func NewSpanID() string { return randomHex(8) }

// randomHex 使用密码学随机源，失败时返回空串由调用方按失败关闭处理。
func randomHex(size int) string {
	var raw [16]byte
	if _, err := rand.Read(raw[:size]); err != nil {
		return ""
	}
	return hex.EncodeToString(raw[:size])
}

// TraceHeader 构造出站 traceparent，版本固定为 00 且采样位沿用 01。
func (t Trace) TraceHeader() string {
	return "00-" + t.TraceID + "-" + t.SpanID + "-01"
}

type traceKey struct{}

// WithTrace 把仅用于诊断的追踪坐标放进上下文。
func WithTrace(ctx context.Context, t Trace) context.Context {
	return context.WithValue(ctx, traceKey{}, t)
}

// TraceFrom 读取上下文中的追踪坐标，未注入时返回零值。
func TraceFrom(ctx context.Context) Trace {
	t, _ := ctx.Value(traceKey{}).(Trace)
	return t
}

// Serve 是统一入口装饰：请求号、追踪、截止、载荷上限与错误映射集中于此。
// 业务处理器不直接调用 WriteFault，避免同一请求产生多个信封。
func Serve(fn HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := ResolveRequestID(r)
		if err != nil {
			w.Header().Set(specconst.HeaderCache, specconst.CacheNoStore)
			LogStep(r.Context(), stepRequestStart, "", err)
			WriteFault(w, err)
			return
		}
		w.Header().Set(specconst.HeaderRequestID, id)
		w.Header().Set(specconst.HeaderCache, specconst.CacheNoStore)
		ctx, cancel := context.WithTimeout(r.Context(), specconst.RequestDeadline)
		defer cancel()
		ctx = WithRequestID(WithTrace(ctx, ResolveTrace(r)), id)
		LogStep(ctx, stepRequestStart, "", nil)
		r.Body = http.MaxBytesReader(w, r.Body, specconst.MaxRequestBody)
		if err = fn(w, r.WithContext(ctx)); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				err = specconst.UpstreamTimeout
				LogStep(ctx, specconst.DeadlineLabel, "", err)
			}
			WriteFault(w, err)
		}
		LogStep(ctx, stepRequestEnd, "", err)
	}
}

// 核心步骤标签与默认日志等级固定，不拼接请求正文或上游原文。
const (
	stepRequestStart = "request_start"
	stepRequestEnd   = "request_end"
	defaultLogLevel  = "INFO"
)

// logLevels 是允许配置的等级；非法值由组合根拒绝启动，不静默降级。
var logLevels = map[string]slog.Level{
	"DEBUG": slog.LevelDebug, "INFO": slog.LevelInfo,
	"WARN": slog.LevelWarn, "ERROR": slog.LevelError,
}

// debugSteps 是高频诊断步骤，降为 DEBUG 以保持 INFO 级日志聚焦核心结果。
var debugSteps = map[string]bool{stepRequestStart: true, "request_decode": true}

// stepOutput 由组合根在启动时配置，测试可替换为缓冲核对可读性。
var stepOutput io.Writer = os.Stderr

// stepLog 输出可读的 key=value 结构化文本，只含脱敏步骤字段。
var stepLog = newStepLog(slog.LevelInfo)

func newStepLog(level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(stepOutput, &slog.HandlerOptions{Level: level}))
}

// ConfigureLog 按组合根注入的等级重建日志器；空值取默认，非法值返回登记错误码。
func ConfigureLog(level string) error {
	if level == "" {
		level = defaultLogLevel
	}
	lvl, ok := logLevels[level]
	if !ok {
		return fmt.Errorf("%w: 日志等级未登记", specconst.Invalid)
	}
	stepLog = newStepLog(lvl)
	return nil
}

// stepLevel 按重要程度定档：4xx 业务拒绝为 WARN，5xx 依赖或内部异常为 ERROR。
func stepLevel(step string, code int) slog.Level {
	if code != specconst.SuccessCode {
		status := code / specconst.StatusDivisor
		if status >= http.StatusBadRequest && status < http.StatusInternalServerError {
			return slog.LevelWarn
		}
		return slog.LevelError
	}
	if debugSteps[step] {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

// LogStep 记录一步核心处理：请求号、追踪号、步骤、操作、结果与登记错误码。
func LogStep(ctx context.Context, step, op string, err error) {
	code, outcome := specconst.SuccessCode, "ok"
	if err != nil {
		code, outcome = int(FaultOf(err)), "failed"
	}
	stepLog.Log(ctx, stepLevel(step, code), "核心步骤 "+step,
		slog.String("request_id", RequestIDFrom(ctx)),
		slog.String("trace_id", TraceFrom(ctx).TraceID),
		slog.String("step", step), slog.String("op", op),
		slog.String("outcome", outcome), slog.Int("code", code))
}

type requestIDKey struct{}

// WithRequestID 把入口请求号放进上下文，供结构化步骤日志按号关联。
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestIDFrom 读取上下文中的入口请求号，未注入时返回空串。
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// DeadlineRemaining 返回剩余预算，供出站适配器使用，不重置入口截止。
func DeadlineRemaining(ctx context.Context) time.Duration {
	until, ok := ctx.Deadline()
	if !ok {
		return specconst.RequestDeadline
	}
	return time.Until(until)
}
