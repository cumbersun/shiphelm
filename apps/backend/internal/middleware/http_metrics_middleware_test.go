package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestHTTPMetricsMiddlewareCountsPanicSeparatelyFromStatus500(t *testing.T) {
	const (
		scope = "outer"
		route = "/api/test/http-metrics-panic"
	)

	beforePanic := httpPanicTotal(scope, http.MethodGet, route)
	handler := NewHTTPMetricsMiddleware(scope, http.MethodGet, route)(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})
	req := httptest.NewRequest(http.MethodGet, route, nil)
	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Fatal("panic was swallowed")
		}
		if recovered != "boom" {
			t.Fatalf("panic = %v", recovered)
		}
		if got := httpPanicTotal(scope, http.MethodGet, route); got != beforePanic+1 {
			t.Fatalf("panic total = %v, want %v", got, beforePanic+1)
		}
	}()
	handler(httptest.NewRecorder(), req)
}

func TestHTTPMetricsMiddlewareDoesNotCountExplicit500AsPanic(t *testing.T) {
	const (
		scope = "outer"
		route = "/api/test/http-metrics-status-500"
	)

	before := httpPanicTotal(scope, http.MethodGet, route)
	handler := NewHTTPMetricsMiddleware(scope, http.MethodGet, route)(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	handler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, route, nil))
	if got := httpPanicTotal(scope, http.MethodGet, route); got != before {
		t.Fatalf("panic total = %v, want %v", got, before)
	}
}

func httpPanicTotal(scope, method, route string) float64 {
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		return 0
	}
	for _, family := range families {
		if family.GetName() != "aicp_http_panics_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			if labels["scope"] == scope && labels["method"] == method && labels["route"] == route {
				return metric.GetCounter().GetValue()
			}
		}
	}
	return 0
}
