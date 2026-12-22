package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestAgentMCPServiceAuth(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{
		AgentMCP: config.AgentMCPConf{ServiceToken: "service-token"},
	}}
	nextCalled := false
	next := func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusNoContent)
	}
	handler := middleware.NewAgentMCPServiceAuthMiddleware(svcCtx)(next)

	req := httptest.NewRequest(http.MethodGet, "/api/agent/requirements/req-1/context", nil)
	req.Header.Set("X-MCP-Service-Token", "service-token")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusNoContent || !nextCalled {
		t.Fatalf("status=%d next=%v", rec.Code, nextCalled)
	}
}

func TestAgentMCPServiceAuthRejectsMissingOrWrongToken(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{
		AgentMCP: config.AgentMCPConf{ServiceToken: "service-token"},
	}}
	handler := middleware.NewAgentMCPServiceAuthMiddleware(svcCtx)(func(http.ResponseWriter, *http.Request) {
		t.Fatal("next handler must not be called")
	})

	for _, token := range []string{"", "wrong-token"} {
		req := httptest.NewRequest(http.MethodGet, "/api/agent/requirements/req-1/context", nil)
		if token != "" {
			req.Header.Set("X-MCP-Service-Token", token)
		}
		rec := httptest.NewRecorder()
		handler(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token=%q status=%d", token, rec.Code)
		}
		var body struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if body.Code != "MCP_SERVICE_UNAUTHORIZED" {
			t.Fatalf("token=%q code=%q", token, body.Code)
		}
	}
}
