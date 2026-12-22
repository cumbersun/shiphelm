package health_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/data-platform/internal/platform/health"
)

type readyCheck struct{ err error }

func (c readyCheck) Ready(context.Context) error { return c.err }

func TestReadinessEndpoint(t *testing.T) {
	mux := http.NewServeMux()
	health.Register(mux, readyCheck{}, "/metrics", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestReadinessEndpointReportsFailure(t *testing.T) {
	mux := http.NewServeMux()
	health.Register(mux, readyCheck{err: errors.New("not ready")}, "/metrics", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", response.Code)
	}
}
