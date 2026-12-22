package middleware

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/pkg/tracing"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"go.opentelemetry.io/otel/trace"
)

// NewHTTPMetricsMiddleware records request throughput, latency, and handler panics per route.
func NewHTTPMetricsMiddleware(scope, method, route string) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			recorder := &statusRecorder{ResponseWriter: w, statusCode: http.StatusOK}
			start := time.Now()

			defer func() {
				duration := time.Since(start)
				statusCode := recorder.statusCode
				if recoverValue := recover(); recoverValue != nil {
					statusCode = http.StatusInternalServerError
					metrics.ObserveHTTPPanic(scope, method, route)
					metrics.ObserveHTTPRequest(scope, method, route, statusCode, duration)
					logAccessAudit(method, route, r, statusCode, duration)
					panic(recoverValue)
				}
				metrics.ObserveHTTPRequest(scope, method, route, statusCode, duration)
				logAccessAudit(method, route, r, statusCode, duration)
			}()

			next(recorder, r)
		}
	}
}

func logAccessAudit(method, route string, r *http.Request, statusCode int, duration time.Duration) {
	if r == nil {
		return
	}
	logx.WithContext(r.Context()).Infow(
		"[audit_access]",
		logx.Field("method", method),
		logx.Field("route", route),
		logx.Field("path", r.URL.Path),
		logx.Field("status", statusCode),
		logx.Field("duration_ms", duration.Milliseconds()),
		logx.Field("rid", traceIDFromRequest(r)),
	)
}

// traceIDFromRequest 取写进 [audit_access] 的 rid。
//
// 回退链里加了 X-Gate-Trace-Id：Abee 代理（/api/abee/limen/*）会把本轮 trace id
// 写回请求头，而本函数在 defer 里执行、排在 handler 之后，读得到那个值。
// OTel 正常时两者本来就是同一个值（代理侧 tracing.FromRequest 优先取 OTel），
// 这条回退只在 OTel 未注入时兜底——保证日志里的 rid 和 Langfuse 上的 trace id
// 在任何情况下都是同一个值，而不是"平时对得上、出问题时对不上"。
//
// 这里只读不生成：真要现生成一个，middleware 和 handler 会各造一个不同的值，
// 反而制造出第二个 id。
func traceIDFromRequest(r *http.Request) string {
	spanCtx := trace.SpanContextFromContext(r.Context())
	if spanCtx.IsValid() {
		return spanCtx.TraceID().String()
	}
	if id := strings.TrimSpace(r.Header.Get(tracing.TraceHeader)); id != "" {
		return id
	}
	return strings.TrimSpace(r.Header.Get("X-Trace-ID"))
}

type statusRecorder struct {
	http.ResponseWriter
	statusCode  int
	wroteHeader bool
}

func (w *statusRecorder) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.statusCode = code
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (w *statusRecorder) Flush() {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	return hijacker.Hijack()
}

func (w *statusRecorder) Push(target string, opts *http.PushOptions) error {
	pusher, ok := w.ResponseWriter.(http.Pusher)
	if !ok {
		return http.ErrNotSupported
	}
	return pusher.Push(target, opts)
}

func (w *statusRecorder) ReadFrom(reader io.Reader) (int64, error) {
	if readerFrom, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		if !w.wroteHeader {
			w.WriteHeader(http.StatusOK)
		}
		return readerFrom.ReadFrom(reader)
	}
	return io.Copy(w.ResponseWriter, reader)
}
