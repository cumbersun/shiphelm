package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/prometheus/client_golang/prometheus"
)

func TestLimenProxyCountsRejectsBeforeTheHop(t *testing.T) {
	configured := config.Config{}
	configured.Limen.BaseURL = "http://127.0.0.1:9"
	unauthorizedBefore := abeeProxyCount(t, "unauthorized")
	req := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads", nil)
	LimenProxyHandler(&svc.ServiceContext{Config: configured}).ServeHTTP(httptest.NewRecorder(), req)
	if got := abeeProxyCount(t, "unauthorized"); got != unauthorizedBefore+1 {
		t.Fatalf("unauthorized = %v, want %v", got, unauthorizedBefore+1)
	}

	unconfiguredBefore := abeeProxyCount(t, "unconfigured")
	authed := httptest.NewRequest(http.MethodPost, "/api/abee/limen/threads", nil)
	authed = authed.WithContext(context.WithValue(authed.Context(), ctxkey.UserIDKey, "user-1"))
	LimenProxyHandler(&svc.ServiceContext{Config: config.Config{}}).ServeHTTP(httptest.NewRecorder(), authed)
	if got := abeeProxyCount(t, "unconfigured"); got != unconfiguredBefore+1 {
		t.Fatalf("unconfigured = %v, want %v", got, unconfiguredBefore+1)
	}
}

func abeeProxyCount(t *testing.T, result string) float64 {
	t.Helper()
	var count float64
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}
	for _, family := range families {
		if family.GetName() != "aicp_abee_proxy_requests_total" {
			continue
		}
		for _, metric := range family.Metric {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "result" && label.GetValue() == result {
					count += metric.GetCounter().GetValue()
				}
			}
		}
	}
	return count
}
