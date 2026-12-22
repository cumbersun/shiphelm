package middleware

import (
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"strings"
	"testing"
)

func TestAgentMCPServiceCredentialNeverReachesOuterErrorDump(t *testing.T) {
	for _, scenario := range []string{"downstream_503", "wrong_service_token", "user_auth_unavailable", "success"} {
		t.Run(scenario, func(t *testing.T) {
			const secret = "synthetic-service-credential-do-not-log"
			s := &svc.ServiceContext{Config: config.Config{AgentMCP: config.AgentMCPConf{ServiceToken: secret}}}
			s.Config.Mode="dev"
 s.Config.Auth.HookUserId="test-user"
 s.Config.Auth.DisableMiddleware = scenario != "user_auth_unavailable"
			supplied := secret
			if scenario == "wrong_service_token" {
				supplied = "synthetic-wrong-credential-do-not-log"
			}
			req := httptest.NewRequest(http.MethodGet, "/api/agent/abee-todos?view=mine", nil)
			req.Header.Set("X-MCP-Service-Token", supplied)
			req.Header.Set("Authorization", "Bearer synthetic-user-session-do-not-log")
			req.Header.Set("Cookie", "aicp_token=synthetic-cookie-do-not-log")
			req.Header.Set("X-Request-Id", "safe-request-coordinate")
			called := false
			handler := NewAgentMCPUserAuthMiddleware(s)(NewAgentMCPServiceAuthMiddleware(s)(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Header.Get("Authorization") != "Bearer synthetic-user-session-do-not-log" || r.Header.Get("Cookie") != "aicp_token=synthetic-cookie-do-not-log" {
					t.Fatal("authentication copy lost user credentials")
				}
				if r.Header.Get("X-Request-Id") != "safe-request-coordinate" {
					t.Fatal("lost request coordinate")
				}
				if scenario == "success" {
					w.WriteHeader(http.StatusNoContent)
				} else {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
			}))
			recorder := httptest.NewRecorder()
			handler(recorder, req)
			expected := http.StatusServiceUnavailable
			if scenario == "wrong_service_token" {
				expected = http.StatusUnauthorized
			}
			if scenario == "success" {
				expected = http.StatusNoContent
			}
			if recorder.Code != expected || called != (scenario == "downstream_503" || scenario == "success") {
				t.Fatalf("status=%d called=%v", recorder.Code, called)
			}
			dump, err := httputil.DumpRequest(req, false)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(dump), supplied) {
				t.Fatal("outer HTTP request dump contains service credential")
			}
			if strings.Contains(string(dump), "synthetic-user-session-do-not-log") || strings.Contains(string(dump), "synthetic-cookie-do-not-log") {
				t.Fatal("outer HTTP request dump contains user session credential")
			}
			if strings.Contains(recorder.Body.String(), supplied) {
				t.Fatal("response contains service credential")
			}
		})
	}
}
