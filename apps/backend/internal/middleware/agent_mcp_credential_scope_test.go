package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestAgentMCPAPICredentialScopeMiddleware(t *testing.T) {
	tests := []struct {
		name       string
		auth       ctxkey.AgentMCPAuth
		method     string
		path       string
		wantStatus int
	}{
		{name: "platform session unchanged", auth: ctxkey.AgentMCPAuth{AuthMode: agentcredential.AuthModePlatformSession}, method: http.MethodPost, path: "/api/agent/requirements", wantStatus: http.StatusNoContent},
		{name: "read scope permits mission statistics", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/missions:search", wantStatus: http.StatusNoContent},
		{name: "read scope permits mission get", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodGet, path: "/api/agent/missions/mission-1", wantStatus: http.StatusNoContent},
		{name: "read scope rejects mission create", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/missions", wantStatus: http.StatusForbidden},
		{name: "read scope rejects mission update", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPatch, path: "/api/agent/missions/mission-1", wantStatus: http.StatusForbidden},
		{name: "read scope rejects mission delete", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodDelete, path: "/api/agent/missions/mission-1", wantStatus: http.StatusForbidden},
		{name: "read scope permits search", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/requirements:search", wantStatus: http.StatusNoContent},
		{name: "read scope permits context browse", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/context/v1/browse", wantStatus: http.StatusNoContent},
		{name: "read scope permits context read", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/context/v1/read", wantStatus: http.StatusNoContent},
		{name: "view search", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/query-views:search", wantStatus: http.StatusNoContent},
		{name: "view run", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/query-views/123:run", wantStatus: http.StatusNoContent},
		{name: "view write", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/query-views", wantStatus: http.StatusForbidden},
		{name: "nested run", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/query-views/123/other:run", wantStatus: http.StatusForbidden},
		{name: "empty run", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/query-views/:run", wantStatus: http.StatusForbidden},
		{name: "run suffix", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/query-views/123:run:delete", wantStatus: http.StatusForbidden},
		{name: "read scope permits get", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodGet, path: "/api/agent/requirements/req-1/context", wantStatus: http.StatusNoContent},
		{name: "read scope permits artifact get", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodGet, path: "/api/agent/artifacts/artifact-1", wantStatus: http.StatusNoContent},
		{name: "read scope rejects write", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/requirements", wantStatus: http.StatusForbidden},
		{name: "write scope permits write", auth: apiCredentialAuth(agentcredential.ScopeCodriveWrite), method: http.MethodPatch, path: "/api/agent/requirements/req-1", wantStatus: http.StatusNoContent},
		{name: "unknown post fails closed", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/future-operation", wantStatus: http.StatusForbidden},
		{name: "unknown search post fails closed", auth: apiCredentialAuth(agentcredential.ScopeCodriveRead), method: http.MethodPost, path: "/api/agent/future:search", wantStatus: http.StatusForbidden},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler := NewAgentMCPAPICredentialScopeMiddleware()(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})
			req := httptest.NewRequest(test.method, test.path, nil)
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.AgentMCPAuthKey, test.auth))
			rec := httptest.NewRecorder()

			handler(rec, req)

			if rec.Code != test.wantStatus {
				t.Fatalf("status=%d body=%s, want=%d", rec.Code, rec.Body.String(), test.wantStatus)
			}
			if test.wantStatus == http.StatusForbidden && !strings.Contains(rec.Body.String(), "PERMISSION_DENIED") {
				t.Fatalf("body=%s, want PERMISSION_DENIED", rec.Body.String())
			}
		})
	}
}

func apiCredentialAuth(scopes ...string) ctxkey.AgentMCPAuth {
	return ctxkey.AgentMCPAuth{AuthMode: agentcredential.AuthModeAPICredential, Scopes: scopes}
}

func TestBugReadCredentialAllowsOnlyExactBugReads(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		scopes       []string
		want         int
	}{
		{"POST", "/api/agent/bugs:search", []string{"codrive:bug:read"}, 204},
		{"GET", "/api/agent/bugs/BUG-123", []string{"codrive:bug:read"}, 204},
		{"GET", "/api/agent/requirements/req-1/context", []string{"codrive:bug:read"}, 403},
		{"GET", "/api/agent/bugs/batches/batch-1", []string{"codrive:bug:read"}, 403},
		{"GET", "/api/agent/bugs/bug-1/documents", []string{"codrive:bug:read"}, 403},
		{"POST", "/api/agent/context/v2/read", []string{"codrive:bug:read"}, 403},
		{"POST", "/api/agent/bugs", []string{"codrive:bug:read"}, 403},
		{"PATCH", "/api/agent/bugs/bug-1", []string{"codrive:bug:read"}, 403},
		{"GET", "/api/agent/requirements/req-1/context", []string{"codrive:bug:read", "codrive:read"}, 403},
		{"POST", "/api/agent/bugs", []string{"codrive:bug:read", "codrive:write"}, 403},
	} {
		t.Run(tc.method+tc.path+strings.Join(tc.scopes, ","), func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.AgentMCPAuthKey, apiCredentialAuth(tc.scopes...)))
			rec := httptest.NewRecorder()
			NewAgentMCPAPICredentialScopeMiddleware()(NewAgentMCPPermissionMiddleware(&svc.ServiceContext{})(func(w http.ResponseWriter, r *http.Request) {
				if !ctxkey.AgentBugReadAll(r.Context()) {
					t.Fatal("BUG capability missing")
				}
				if r.Context().Value(ctxkey.PermissionDataKey) != nil {
					t.Fatal("global role/scope widened")
				}
				w.WriteHeader(204)
			}))(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got %d want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
