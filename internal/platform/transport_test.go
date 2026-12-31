package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

func TestResolveRequestID(t *testing.T) {
	cases := []struct {
		name   string
		values []string
		keep   bool
	}{
		{"合法请求号透传", []string{"req-k1"}, true},
		{"缺失生成", nil, false},
		{"重复生成", []string{"a", "b"}, false},
		{"非法字符生成", []string{"bad/../id"}, false},
		{"超长生成", []string{strings.Repeat("a", specconst.MaxIdentifierLen+1)}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			for _, v := range c.values {
				r.Header.Add(specconst.HeaderRequestID, v)
			}
			got, err := ResolveRequestID(r)
			if err != nil || got == "" || !requestIDPattern.MatchString(got) {
				t.Fatalf("请求号=%q 错误=%v", got, err)
			}
			if c.keep && got != c.values[0] {
				t.Fatalf("可信入口应透传同一请求号，实际=%q", got)
			}
			if !c.keep && len(c.values) == 1 && got == c.values[0] {
				t.Fatalf("非法请求号未被重建")
			}
		})
	}
}

func TestResolveTrace(t *testing.T) {
	valid := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	cases := []struct {
		name, parent string
		rebuilt      bool
	}{
		{"缺失重建", "", true},
		{"非法重建", "not-a-traceparent", true},
		{"全零重建", "00-00000000000000000000000000000000-0000000000000000-01", true},
		{"可信父链接续", valid, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if c.parent != "" {
				r.Header.Set(specconst.HeaderTraceParent, c.parent)
			}
			got := ResolveTrace(r)
			if got.Rebuilt != c.rebuilt || len(got.TraceID) != 32 || len(got.SpanID) != 16 {
				t.Fatalf("追踪坐标异常: %+v", got)
			}
			if !c.rebuilt && got.TraceID != strings.Split(c.parent, "-")[1] {
				t.Fatal("可信链路未保持同一 Trace ID")
			}
		})
	}
}

func TestFaultStatusEquation(t *testing.T) {
	codes := []Fault{
		specconst.InvalidFormat, specconst.Missing, specconst.Invalid,
		specconst.Unauthorized, specconst.Expired, specconst.Forbidden,
		specconst.NotFound, specconst.KeyMismatch, specconst.Precondition,
		specconst.RateLimited, specconst.Internal, specconst.BadUpstream,
		specconst.PolicyDown, specconst.DependencyDown, specconst.UpstreamTimeout,
	}
	for _, code := range codes {
		t.Run(code.Error(), func(t *testing.T) {
			if code.Status() != int(code)/1000 || code.Status() < 400 {
				t.Fatalf("错误码 %d 状态映射非法", code)
			}
		})
	}
}

func TestServeHeadersAndErrors(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		status    int
		code      int
		challenge bool
	}{
		{"成功信封", nil, 200, 0, false},
		{"凭据无效", specconst.Unauthorized, 401, int(specconst.Unauthorized), true},
		{"授权依赖不可用", specconst.PolicyDown, 503, int(specconst.PolicyDown), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := Serve(func(w http.ResponseWriter, r *http.Request) error {
				if c.err != nil {
					return c.err
				}
				WriteOK(w, map[string]any{"items": []any{}})
				return nil
			})
			w := httptest.NewRecorder()
			h(w, httptest.NewRequest(http.MethodGet, "/", nil))
			if w.Code != c.status || w.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore {
				t.Fatalf("状态=%d 头=%v", w.Code, w.Header())
			}
			var env Envelope
			if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.Code != c.code {
				t.Fatalf("信封=%s 错误=%v", w.Body, err)
			}
			if c.challenge != (w.Header().Get(specconst.HeaderChallenge) == specconst.BearerChallenge) {
				t.Fatalf("401 challenge 不符合契约: %v", w.Header())
			}
		})
	}
}

func TestMethodNotAllowedHasNoBody(t *testing.T) {
	w := httptest.NewRecorder()
	WriteMethodNotAllowed(w, "GET, POST")
	if w.Code != http.StatusMethodNotAllowed || w.Body.Len() != 0 {
		t.Fatalf("405 应无正文: %d %s", w.Code, w.Body)
	}
	w.Header().Set(specconst.HeaderRequestID, "req-405")
	if w.Header().Get(specconst.HeaderAllow) != "GET, POST" ||
		w.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore {
		t.Fatalf("405 响应头缺失: %v", w.Header())
	}
}

func TestMeasureLimits(t *testing.T) {
	cases := []struct {
		name  string
		usage Usage
		multi bool
		want  bool
	}{
		{"均未命中", Usage{}, false, false},
		{"单项命中", Usage{RequestBytes: specconst.MaxRequestBody + 1}, false, true},
		{"多项同时命中", Usage{
			RequestBytes:   specconst.MaxRequestBody + 1,
			CrossKindItems: specconst.MaxLimit*specconst.MaxContextKinds + 1,
			Elapsed:        specconst.RequestDeadline + time.Second,
		}, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := MeasureLimits(c.usage)
			if (err != nil) != c.want {
				t.Fatalf("量测结果=%v 期望命中=%v", err, c.want)
			}
			var le *LimitsError
			if c.multi && (err == nil || !asLimitsError(err, &le) || len(le.Hits) < 2) {
				t.Fatalf("多重命中未显式列出类别: %v", err)
			}
		})
	}
}

// asLimitsError 是测试内辅助断言，不修改进程全局行为。
func asLimitsError(err error, target **LimitsError) bool {
	le, ok := err.(*LimitsError)
	if ok {
		*target = le
	}
	return ok
}

// TestFaultEnvelopeCarriesCodeAndMessage 逐码核对异常响应必须同时带错误码与错误描述。
func TestFaultEnvelopeCarriesCodeAndMessage(t *testing.T) {
	codes := []Fault{
		specconst.InvalidFormat, specconst.Missing, specconst.Invalid,
		specconst.Unauthorized, specconst.Expired, specconst.Forbidden,
		specconst.NotFound, specconst.ConflictState, specconst.KeyMismatch,
		specconst.Precondition, specconst.RateLimited, specconst.Internal,
		specconst.BadUpstream, specconst.DatabaseDown, specconst.PolicyDown,
		specconst.DependencyDown, specconst.CapacityExhaust, specconst.UpstreamTimeout,
	}
	for _, code := range codes {
		t.Run(strconv.Itoa(int(code)), func(t *testing.T) {
			w := httptest.NewRecorder()
			WriteFault(w, code)
			assertFaultEnvelope(t, w, int(code), code.Message())
		})
	}
	t.Run("未知错误收敛为内部异常", func(t *testing.T) {
		w := httptest.NewRecorder()
		WriteFault(w, errors.New("不含错误码的异常"))
		assertFaultEnvelope(t, w, int(specconst.Internal), specconst.Internal.Message())
	})
	t.Run("多重上限命中仍带错误码", func(t *testing.T) {
		w := httptest.NewRecorder()
		WriteFault(w, &LimitsError{Code: specconst.Invalid, Hits: []string{HitRequestBody, HitDeadline}})
		assertFaultEnvelope(t, w, int(specconst.Invalid), specconst.Invalid.Message())
	})
	t.Run("空描述兜底为内部异常", func(t *testing.T) {
		w := httptest.NewRecorder()
		write(w, http.StatusBadRequest, int(specconst.Invalid), "", nil)
		assertFaultEnvelope(t, w, int(specconst.Internal), specconst.Internal.Message())
	})
	t.Run("错误文本自带码与描述", func(t *testing.T) {
		for _, code := range codes {
			text := code.Error()
			if !strings.HasPrefix(text, strconv.Itoa(int(code))) ||
				!strings.Contains(text, code.Message()) || text == code.Message() {
				t.Fatalf("错误文本缺少码或描述: %q", text)
			}
		}
	})
}

// TestTraceStateContinuationAndRebuild 可信父链才接续 tracestate，重建时一律丢弃。
func TestTraceStateContinuationAndRebuild(t *testing.T) {
	parent := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	cases := []struct {
		name   string
		tracep string
		states []string
		want   string
	}{
		{"可信父链接续", parent, []string{"vendor-a=value-1,vendor-b=value-2"},
			"vendor-a=value-1,vendor-b=value-2"},
		{"缺父链重建", "", []string{"vendor-a=value-1"}, ""},
		{"非法父链重建", "not-a-traceparent", []string{"vendor-a=value-1"}, ""},
		{"重复头丢弃", parent, []string{"vendor-a=1", "vendor-b=2"}, ""},
		{"非法规格丢弃", parent, []string{"Vendor A=value with spaces"}, ""},
		{"超长丢弃", parent, []string{"a=" + strings.Repeat("v", specconst.MaxTraceStateLen)}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if c.tracep != "" {
				r.Header.Set(specconst.HeaderTraceParent, c.tracep)
			}
			for _, state := range c.states {
				r.Header.Add(specconst.HeaderTraceState, state)
			}
			got := ResolveTrace(r)
			if got.TraceState != c.want || got.Rebuilt && got.TraceState != "" {
				t.Fatalf("tracestate 接续或重建不符: %+v", got)
			}
		})
	}
}

// TestServeCommonHeaders 表驱动核对公共头、失败信封与 429/503 的 Retry-After。
func TestServeCommonHeaders(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   int
		retry  bool
	}{
		{"成功", nil, http.StatusOK, specconst.SuccessCode, false},
		{"容量限制", specconst.RateLimited, 429, int(specconst.RateLimited), true},
		{"授权依赖不可用", specconst.PolicyDown, 503, int(specconst.PolicyDown), true},
		{"必需依赖不可用", specconst.DependencyDown, 503, int(specconst.DependencyDown), true},
		{"普通 4xx 不带重试", specconst.Invalid, 400, int(specconst.Invalid), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := Serve(func(w http.ResponseWriter, _ *http.Request) error {
				if c.err != nil {
					return c.err
				}
				WriteOK(w, map[string]any{"items": []any{}})
				return nil
			})
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set(specconst.HeaderRequestID, "req-headers-01")
			h(w, r)
			if w.Code != c.status || w.Header().Get(specconst.HeaderRequestID) != "req-headers-01" ||
				w.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore ||
				w.Header().Get(specconst.HeaderContentType) != specconst.JSONMediaType {
				t.Fatalf("公共响应头不符: 状态=%d 头=%v", w.Code, w.Header())
			}
			wantRetry := ""
			if c.retry {
				wantRetry = strconv.Itoa(specconst.DefaultRetryAfterSeconds)
			}
			if got := w.Header().Get(specconst.HeaderRetryAfter); got != wantRetry {
				t.Fatalf("Retry-After=%q 期望=%q", got, wantRetry)
			}
			var env Envelope
			if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.Code != c.code ||
				env.Message == "" {
				t.Fatalf("三字段信封不符: %s / %v", w.Body, err)
			}
			if c.err != nil && env.Data != nil {
				t.Fatalf("失败信封 data 不是 null: %s", w.Body)
			}
		})
	}
}

// TestMethodPolicyNoBodyWithAllow 核对注册目录的方法不允许响应无正文且补齐公共头。
func TestMethodPolicyNoBodyWithAllow(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /internal/v1/known", func(w http.ResponseWriter, _ *http.Request) {
		WriteOK(w, map[string]any{"items": []any{}})
	})
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/internal/v1/known", nil)
	r.Header.Set(specconst.HeaderRequestID, "req-405-01")
	WithMethodPolicy(mux).ServeHTTP(w, r)
	if w.Code != http.StatusMethodNotAllowed || w.Body.Len() != 0 ||
		w.Header().Get(specconst.HeaderAllow) == "" ||
		w.Header().Get(specconst.HeaderRequestID) != "req-405-01" ||
		w.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore ||
		w.Header().Get(specconst.HeaderContentType) != "" {
		t.Fatalf("405 公共线规不符: 状态=%d 正文=%q 头=%v", w.Code, w.Body, w.Header())
	}
}

// TestUntrustedHeadersNotUsedForIdentityOrIdempotency 伪造请求号与追踪头只参与诊断。
func TestUntrustedHeadersNotUsedForIdentityOrIdempotency(t *testing.T) {
	h := Serve(func(w http.ResponseWriter, r *http.Request) error {
		WriteOK(w, map[string]string{
			"authorization": r.Header.Get(specconst.HeaderAuthorization),
			"idempotency":   r.Header.Get(specconst.HeaderIdempotency),
			"request_id":    RequestIDFrom(r.Context()),
			"trace_id":      TraceFrom(r.Context()).TraceID,
		})
		return nil
	})
	cases := []struct {
		name, requestID, parent, state string
	}{
		{"基线", "req-a", "", ""},
		{"伪造请求号", "bad/../id", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
			"vendor-a=1"},
		{"不可信追踪头", "req-a", "not-a-traceparent", "vendor-a=1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set(specconst.HeaderRequestID, c.requestID)
			r.Header.Set(specconst.HeaderAuthorization, "Bearer token-01")
			r.Header.Set(specconst.HeaderIdempotency, "key-01")
			if c.parent != "" {
				r.Header.Set(specconst.HeaderTraceParent, c.parent)
				r.Header.Set(specconst.HeaderTraceState, c.state)
			}
			h(w, r)
			var env struct {
				Code int               `json:"code"`
				Data map[string]string `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
				t.Fatal(err)
			}
			out := env.Data
			if out["authorization"] != "Bearer token-01" || out["idempotency"] != "key-01" ||
				out["request_id"] == "" || out["trace_id"] == "" {
				t.Fatalf("身份或幂等判定受追踪头影响: %+v", out)
			}
		})
	}
}

// TestAuthorityFaultKeepsOwnCode 核对 503002 不写成 403001，且传输层不猜码。
func TestAuthorityFaultKeepsOwnCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want Fault
	}{
		{"授权依赖不可用", specconst.PolicyDown, specconst.PolicyDown},
		{"必需依赖不可用", specconst.DependencyDown, specconst.DependencyDown},
		{"无权操作", specconst.Forbidden, specconst.Forbidden},
		{"上游原文含他码", errors.New("403001 无操作权限"), specconst.Internal},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FaultOf(c.err); got != c.want {
				t.Fatalf("层间码=%d 期望=%d", got, c.want)
			}
			w := httptest.NewRecorder()
			WriteFault(w, c.err)
			assertFaultEnvelope(t, w, int(c.want), c.want.Message())
		})
	}
	if specconst.PolicyDown.Status() == specconst.Forbidden.Status() {
		t.Fatal("503002 与 403001 状态被合并")
	}
}

// assertFaultEnvelope 断言失败信封三字段齐全，且状态码与错误码等式成立。
func assertFaultEnvelope(t *testing.T, w *httptest.ResponseRecorder, code int, text string) {
	t.Helper()
	var env Envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("失败信封不可解析: %v", err)
	}
	if env.Code != code || env.Code == specconst.SuccessCode || env.Message == "" ||
		env.Message != text || env.Data != nil {
		t.Fatalf("失败信封缺错误码或错误描述: %s", w.Body)
	}
	if w.Code != code/specconst.StatusDivisor {
		t.Fatalf("状态码 %d 与错误码 %d 不匹配", w.Code, code)
	}
}

// TestLogStepDesensitized 核对核心步骤日志字段齐全且不含敏感正文。
func TestLogStepDesensitized(t *testing.T) {
	var buf bytes.Buffer
	previous := stepLog
	stepLog = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	defer func() { stepLog = previous }()
	trace := Trace{TraceID: "0123456789abcdef0123456789abcdef"}
	ctx := WithRequestID(WithTrace(context.Background(), trace), "req-log-01")
	LogStep(ctx, "identity_verify", "retrieveAuthorizedKnowledge", specconst.Forbidden)
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("步骤日志非结构化: %v", err)
	}
	for key, want := range map[string]any{
		"request_id": "req-log-01", "trace_id": trace.TraceID,
		"step": "identity_verify", "op": "retrieveAuthorizedKnowledge", "outcome": "failed",
		"code": float64(specconst.Forbidden), "level": "WARN",
	} {
		if got[key] != want {
			t.Fatalf("步骤日志字段 %s=%v 期望 %v", key, got[key], want)
		}
	}
	for _, key := range []string{"query", "excerpt", "token", "authorization", "body"} {
		if _, ok := got[key]; ok {
			t.Fatalf("步骤日志含敏感字段 %s", key)
		}
	}
}

// TestServeLogsCoreSteps 核对入口与出口步骤日志按同一请求号关联并分级。
func TestServeLogsCoreSteps(t *testing.T) {
	var buf bytes.Buffer
	previous := stepLog
	stepLog = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	defer func() { stepLog = previous }()
	h := Serve(func(w http.ResponseWriter, r *http.Request) error { return specconst.Forbidden })
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set(specconst.HeaderRequestID, "req-step-01")
	h(w, r)
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("入口/出口步骤日志条数=%d", len(lines))
	}
	for i, line := range lines {
		var got map[string]any
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Fatalf("步骤日志非结构化: %v", err)
		}
		want, level := stepRequestStart, "DEBUG"
		if i == 1 {
			want, level = stepRequestEnd, "WARN"
		}
		if got["request_id"] != "req-step-01" || got["trace_id"] == "" ||
			got["step"] != want || got["level"] != level {
			t.Fatalf("步骤日志缺少请求号、追踪号、步骤或等级: %v", got)
		}
		if i == 1 && got["code"] != float64(specconst.Forbidden) {
			t.Fatalf("出口步骤未登记错误码: %v", got)
		}
	}
}

// TestStepLevels 核对步骤按重要程度分档：诊断 DEBUG、正常 INFO、4xx WARN、5xx ERROR。
func TestStepLevels(t *testing.T) {
	cases := []struct {
		name, step string
		err        error
		want       slog.Level
	}{
		{"高频诊断步骤", stepRequestStart, nil, slog.LevelDebug},
		{"正常核心步骤", "identity_verify", nil, slog.LevelInfo},
		{"业务拒绝", "permit_decision", specconst.Forbidden, slog.LevelWarn},
		{"依赖故障", "knowledge_retrieve", specconst.PolicyDown, slog.LevelError},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code := specconst.SuccessCode
			if c.err != nil {
				code = int(FaultOf(c.err))
			}
			if got := stepLevel(c.step, code); got != c.want {
				t.Fatalf("步骤=%s 等级=%v 期望=%v", c.step, got, c.want)
			}
		})
	}
}

// TestConfigureLogLevel 核对等级可配置且非法值拒绝、不静默降级。
func TestConfigureLogLevel(t *testing.T) {
	previous := stepLog
	defer func() { stepLog = previous }()
	cases := []struct {
		name, level string
		wantErr     bool
		infoEnabled bool
	}{
		{"默认 INFO", "INFO", false, true},
		{"仅告警以上", "WARN", false, false},
		{"诊断全开", "DEBUG", false, true},
		{"非法等级拒绝", "TRACE", true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ConfigureLog(c.level)
			if (err != nil) != c.wantErr {
				t.Fatalf("日志等级=%s 错误=%v", c.level, err)
			}
			if c.wantErr {
				return
			}
			if stepLog.Enabled(context.Background(), slog.LevelInfo) != c.infoEnabled ||
				!stepLog.Enabled(context.Background(), slog.LevelError) {
				t.Fatalf("日志等级未生效: %s", c.level)
			}
		})
	}
}

// TestStepLogReadable 核对文本日志含可读消息与全部脱敏字段。
func TestStepLogReadable(t *testing.T) {
	var buf bytes.Buffer
	previous, output := stepLog, stepOutput
	stepOutput = &buf
	defer func() { stepLog, stepOutput = previous, output }()
	if err := ConfigureLog("DEBUG"); err != nil {
		t.Fatal(err)
	}
	LogStep(WithRequestID(context.Background(), "req-readable"), "identity_verify",
		"retrieveAuthorizedKnowledge", nil)
	text := buf.String()
	for _, token := range []string{"level=INFO", "msg=", "核心步骤", "request_id=req-readable",
		"trace_id=", "step=identity_verify", "op=retrieveAuthorizedKnowledge", "outcome=ok", "code=0"} {
		if !strings.Contains(text, token) {
			t.Fatalf("日志不可读或缺字段 %s: %s", token, text)
		}
	}
}
