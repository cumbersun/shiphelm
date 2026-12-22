package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestTransflowCallbackAuthUsesDedicatedBearerTokens(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{TransflowIntegration: config.TransflowIntegrationConf{
		Enabled: true,
		Inbound: config.TransflowInboundConf{Tokens: []string{"current", "previous"}},
	}}}
	called := false
	handler := NewTransflowCallbackAuthMiddleware(svcCtx)(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/api/integrations/transflow/v1/business-lines", nil)
	request.Header.Set("Authorization", "Bearer previous")
	response := httptest.NewRecorder()
	handler(response, request)
	if response.Code != http.StatusNoContent || !called {
		t.Fatalf("status=%d called=%v", response.Code, called)
	}

	called = false
	request = httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/transflow/v1/business-lines", nil)
	request.Header.Set("Authorization", "Bearer wrong")
	response = httptest.NewRecorder()
	handler(response, request)
	if response.Code != http.StatusUnauthorized || called {
		t.Fatalf("status=%d called=%v", response.Code, called)
	}
}
