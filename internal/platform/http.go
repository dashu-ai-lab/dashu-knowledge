// Package platform 提供宿主的公共传输底座：信封、错误映射、请求号、追踪与限额。
// 业务规则不在此包实现，端口适配仅把外部协议语义转换成应用层可判定的错误码。
package platform

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// Envelope 是接口规范 §2.1 固定的三字段响应；data 为空也必须出现。
type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// Fault 是应用层传递的错误码别名，避免各层重复声明。
type Fault = specconst.Fault

// FaultOf 从 error 提取已登记错误码，未知错误归为服务内部异常。
// 只有明确登记的错误码才允许外传，避免上游异常栈或原文泄露。
func FaultOf(err error) Fault {
	var f Fault
	if errors.As(err, &f) {
		return f
	}
	return specconst.Internal
}

// WriteOK 输出成功信封，固定 code 与 message，并补齐公共响应头。
func WriteOK(w http.ResponseWriter, data any) {
	write(w, http.StatusOK, specconst.SuccessCode, specconst.SuccessMessage, data)
}

// WriteCreated 输出创建成功信封，Location 指向同一宿主的新权威对象。
func WriteCreated(w http.ResponseWriter, location, etag string, data any) {
	w.Header().Set(specconst.HeaderLocation, location)
	w.Header().Set(specconst.HeaderETag, etag)
	write(w, http.StatusCreated, specconst.SuccessCode, specconst.SuccessMessage, data)
}

// WriteOKETag 输出带强 ETag 的 200 信封，供条件写与详情读回使用。
func WriteOKETag(w http.ResponseWriter, etag string, data any) {
	w.Header().Set(specconst.HeaderETag, etag)
	write(w, http.StatusOK, specconst.SuccessCode, specconst.SuccessMessage, data)
}

// StrongETag 把不透明版本标签包成单个双引号强标签。
func StrongETag(tag string) string { return `"` + tag + `"` }

// WriteFault 输出失败信封：安全文案、data 固定为 null、状态由错误码推导。
func WriteFault(w http.ResponseWriter, err error) {
	f := FaultOf(err)
	if f.Status() == http.StatusUnauthorized || f == specconst.Expired {
		w.Header().Set(specconst.HeaderChallenge, specconst.BearerChallenge)
	}
	if f == specconst.RateLimited || f == specconst.PolicyDown ||
		f == specconst.DependencyDown || f == specconst.CapacityExhaust {
		w.Header().Set(specconst.HeaderRetryAfter, strconv.Itoa(specconst.DefaultRetryAfterSeconds))
	}
	write(w, f.Status(), int(f), f.Message(), nil)
}

// write 统一写入 JSON 信封；异常响应必须同时带错误码与错误描述。
func write(w http.ResponseWriter, status, code int, text string, data any) {
	if status >= http.StatusBadRequest && (code == specconst.SuccessCode || text == "") {
		status, code, text = specconst.Internal.Status(), int(specconst.Internal),
			specconst.Internal.Message()
	}
	w.Header().Set(specconst.HeaderContentType, specconst.JSONMediaType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Envelope{Code: code, Message: text, Data: data})
}

// WriteMethodNotAllowed 返回无正文 405，并带 Allow、请求号与 no-store。
func WriteMethodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set(specconst.HeaderAllow, allow)
	w.Header().Set(specconst.HeaderCache, specconst.CacheNoStore)
	w.WriteHeader(http.StatusMethodNotAllowed)
}

// methodGuard 截留 ServeMux 自带的 405 正文，交由统一入口补公共头后重发。
type methodGuard struct {
	http.ResponseWriter
	status int
}

func (g *methodGuard) WriteHeader(status int) {
	if status == http.StatusMethodNotAllowed {
		g.status = status
		return
	}
	g.ResponseWriter.WriteHeader(status)
}

func (g *methodGuard) Write(p []byte) (int, error) {
	if g.status == http.StatusMethodNotAllowed {
		return len(p), nil
	}
	return g.ResponseWriter.Write(p)
}

// WithMethodPolicy 只改写方法不允许响应，不改目录注册或业务处理器。
func WithMethodPolicy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := ResolveRequestID(r)
		g := &methodGuard{ResponseWriter: w}
		next.ServeHTTP(g, r)
		if g.status != http.StatusMethodNotAllowed {
			return
		}
		allow := w.Header().Get(specconst.HeaderAllow)
		w.Header().Del(specconst.HeaderContentType)
		if err == nil {
			w.Header().Set(specconst.HeaderRequestID, id)
		}
		WriteMethodNotAllowed(w, allow)
	})
}
