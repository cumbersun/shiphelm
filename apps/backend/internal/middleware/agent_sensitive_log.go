package middleware

import (
	"net/http"
	"path"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/pkg/mcptoken"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	zerohandler "github.com/zeromicro/go-zero/rest/handler"
)

// Replace the outer server's built-in body logger. At this point the scope has
// not been authenticated, so API credentials and administrative requests use metadata only.
// Other requests retain the configured go-zero logging behavior.
func NewAgentSafeHTTPLogMiddleware(verbose bool) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		var ordinary http.Handler = zerohandler.LogHandler(next)
		if verbose {
			ordinary = zerohandler.DetailedLogHandler(next)
		}
		return func(w http.ResponseWriter, r *http.Request) {
			// go-zero matches the cleaned path but passes the original URL to middleware.
			cleanPath := path.Clean(r.URL.Path)
			bearer := readBearerToken(r)
			sensitive := strings.HasPrefix(cleanPath, "/api/agent/bug-read-credentials") ||
				cleanPath == "/api/mcp/tokens" ||
				strings.HasPrefix(cleanPath, "/api/mcp/tokens/") ||
				cleanPath == "/api/execution/local-gateway/install-token" ||
				cleanPath == "/api/execution/local-gateway/setup-ticket" ||
				cleanPath == "/api/execution/local-gateway/devices" ||
				strings.HasPrefix(cleanPath, "/api/execution/local-gateway/devices/") ||
				strings.HasPrefix(cleanPath, "/internal/v1/local-gateways/") ||
				agentcredential.HasSecretPrefix(bearer) ||
				mcptoken.HasPrefix(bearer)
			var route string
			switch {
			case cleanPath == "/api/console" || strings.HasPrefix(cleanPath, "/api/console/"):
				route = "/api/console"
			case cleanPath == "/api/notifications/summary":
				route = "/api/notifications/summary"
			}
			if !sensitive && route == "" {
				ordinary.ServeHTTP(w, r)
				return
			}
			started := time.Now()
			response := &agentPrivateResponseWriter{ResponseWriter: w, status: http.StatusOK}
			// No request/response buffering, header dumps or payload/error text.
			defer func() {
				logger := logx.WithContext(r.Context())
				if route != "" {
					logger = logger.WithFields(logx.Field("route", route))
				}
				logf := logger.Infof
				if route != "" && response.status >= http.StatusInternalServerError {
					logf = logger.Errorf
				}
				logf("agent private HTTP method=%s status=%d duration_ms=%d", r.Method, response.status, time.Since(started).Milliseconds())
			}()
			next(response, r)
		}
	}
}

type agentPrivateResponseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *agentPrivateResponseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *agentPrivateResponseWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}
func (w *agentPrivateResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *agentPrivateResponseWriter) Flush() {
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}
