package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

func TestTransflowMutationCallbacksUseInnerPrefix(t *testing.T) {
	inner, err := rest.NewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	RegisterInnerRoutes(inner, &svc.ServiceContext{Config: config.Config{
		TransflowIntegration: config.TransflowIntegrationConf{
			Enabled: true,
			Inbound: config.TransflowInboundConf{Tokens: []string{"callback-token"}},
		},
	}})

	want := []string{
		"/internal/v1/integrations/transflow/v1/translation-orders",
		"/internal/v1/integrations/transflow/v1/translation-orders/status",
	}
	for _, path := range want {
		if !hasRoute(inner.Routes(), http.MethodPost, path) {
			t.Fatalf("callback route %s is missing from Inner", path)
		}
	}
}

func TestInnerTransflowMutationCallbackUsesBearerWithoutSSO(t *testing.T) {
	inner, err := rest.NewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	RegisterInnerRoutes(inner, &svc.ServiceContext{Config: config.Config{
		TransflowIntegration: config.TransflowIntegrationConf{
			Enabled: true,
			Inbound: config.TransflowInboundConf{Tokens: []string{"callback-token"}},
		},
	}})

	path := "/internal/v1/integrations/transflow/v1/translation-orders"
	route := findRoute(inner.Routes(), http.MethodPost, path)
	if route == nil {
		t.Fatalf("callback route %s is missing", path)
	}

	request := httptest.NewRequest(http.MethodPost, path, nil)
	response := httptest.NewRecorder()
	route.Handler(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("without callback bearer status = %d, want 401", response.Code)
	}

	request = httptest.NewRequest(http.MethodPost, path, nil)
	request.Header.Set("Authorization", "Bearer callback-token")
	response = httptest.NewRecorder()
	route.Handler(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("with callback bearer status = %d, want handler-level 503 from unconfigured store", response.Code)
	}
}

func hasRoute(routes []rest.Route, method, path string) bool {
	return findRoute(routes, method, path) != nil
}

func findRoute(routes []rest.Route, method, path string) *rest.Route {
	for _, route := range routes {
		if route.Method == method && route.Path == path {
			return &route
		}
	}
	return nil
}
