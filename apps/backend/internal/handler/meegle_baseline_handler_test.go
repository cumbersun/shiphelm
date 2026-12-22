package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestMeegleBaselineGatewayErrorIsReadable(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("from") || r.URL.Query().Has("to") {
			t.Error("cleared dates must remain unfiltered")
		}
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html><h1>502 Bad Gateway</h1><hr>nginx/1.24.0</html>"))
	}))
	defer upstream.Close()
	ctx := &svc.ServiceContext{}
	ctx.Config.Auth.DisableMiddleware = true
	ctx.Config.MeegleMetric = config.MeegleMetricConf{BaseURL: upstream.URL, TimeoutSeconds: 2}
	for name, handler := range map[string]http.HandlerFunc{
		"baseline": GetMeegleBaselineHandler(ctx),
		"details":  GetMeegleBaselineDetailsHandler(ctx),
	} {
		t.Run(name, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler(response, httptest.NewRequest(http.MethodGet, "/?period=month", nil))
			body := response.Body.String()
			if response.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d", response.Code)
			}
			if !strings.Contains(body, "Meegle 基线服务暂时不可用，请稍后重试") || strings.Contains(body, "nginx") || strings.Contains(body, "Bad Gateway") {
				t.Fatalf("unexpected user-facing error: %s", body)
			}
		})
	}
}
