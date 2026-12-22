package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
)

const (
	taskProgressDailyScanPath             = "/internal/v1/task-progress/daily-scan"
	taskProgressDailyScanResponseMaxBytes = 64 << 10
)

type taskProgressDailyScanProxy struct {
	endpoint   string
	serviceKey string
	client     *http.Client
}

// PostTaskProgressDailyScanProxyHandler exposes Data Platform's cluster-only
// asynchronous scan trigger through Backend's authenticated internal API.
func PostTaskProgressDailyScanProxyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	proxy, proxyErr := newTaskProgressDailyScanProxy(svcCtx)
	return func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		logger := logx.WithContext(r.Context())
		if proxyErr != nil {
			logger.Errorf("TaskProgress daily scan proxy rejected: outcome=not_configured duration_ms=%d error=%v", time.Since(startedAt).Milliseconds(), proxyErr)
			writeTaskProgressDailyScanProxyError(r, w, http.StatusServiceUnavailable, "task progress daily scan proxy is not configured")
			return
		}
		request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, proxy.endpoint, nil)
		if err != nil {
			logger.Errorf("TaskProgress daily scan proxy rejected: outcome=request_build_failed duration_ms=%d error=%v", time.Since(startedAt).Milliseconds(), err)
			writeTaskProgressDailyScanProxyError(r, w, http.StatusServiceUnavailable, "task progress daily scan proxy is not configured")
			return
		}
		request.Header.Set("X-Service-Token", proxy.serviceKey)

		response, err := proxy.client.Do(request)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				logger.Errorf("TaskProgress daily scan proxy failed: outcome=trigger_timeout duration_ms=%d error=%v", time.Since(startedAt).Milliseconds(), err)
				writeTaskProgressDailyScanProxyError(r, w, http.StatusGatewayTimeout, "Data Platform TaskEngine daily scan trigger timed out")
				return
			}
			logger.Errorf("TaskProgress daily scan proxy failed: outcome=upstream_unavailable duration_ms=%d error=%v", time.Since(startedAt).Milliseconds(), err)
			writeTaskProgressDailyScanProxyError(r, w, http.StatusBadGateway, "Data Platform TaskEngine daily scan is unavailable")
			return
		}
		defer response.Body.Close()

		body, err := io.ReadAll(io.LimitReader(response.Body, taskProgressDailyScanResponseMaxBytes+1))
		if err != nil || len(body) > taskProgressDailyScanResponseMaxBytes {
			logger.Errorf("TaskProgress daily scan proxy failed: outcome=invalid_upstream_response http_status=%d duration_ms=%d error=%v", response.StatusCode, time.Since(startedAt).Milliseconds(), err)
			writeTaskProgressDailyScanProxyError(r, w, http.StatusBadGateway, "Data Platform TaskEngine daily scan returned an invalid response")
			return
		}
		// Keep this log metadata-only: the downstream body and service token can
		// contain operational details that must not be copied into Backend logs.
		logger.Infof("TaskProgress daily scan proxy completed: outcome=upstream_response http_status=%d duration_ms=%d", response.StatusCode, time.Since(startedAt).Milliseconds())
		if contentType := strings.TrimSpace(response.Header.Get("Content-Type")); contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(response.StatusCode)
		_, _ = w.Write(body)
	}
}

func taskProgressDailyScanRoutes(svcCtx *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		{Method: http.MethodPost, Path: "/task-progress/daily-scan", Handler: PostTaskProgressDailyScanProxyHandler(svcCtx)},
	}
}

func writeTaskProgressDailyScanProxyError(r *http.Request, w http.ResponseWriter, status int, message string) {
	httpx.WriteJsonCtx(r.Context(), w, status, struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    any    `json:"data"`
	}{Code: status, Message: message, Data: nil})
}

func newTaskProgressDailyScanProxy(svcCtx *svc.ServiceContext) (*taskProgressDailyScanProxy, error) {
	if svcCtx == nil {
		return nil, errors.New("service context is required")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(svcCtx.Conf().TaskProgress.DataPlatformBaseURL), "/")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("invalid Data Platform base URL")
	}
	serviceKey := strings.TrimSpace(svcCtx.Conf().TaskProgress.ServiceToken)
	if serviceKey == "" {
		return nil, errors.New("Data Platform service token is required")
	}
	return &taskProgressDailyScanProxy{
		endpoint:   baseURL + taskProgressDailyScanPath,
		serviceKey: serviceKey,
		client:     &http.Client{Timeout: svcCtx.ConfPtr().TaskProgressDailyScanTriggerTimeout()},
	}, nil
}
