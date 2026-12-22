package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestCheckIdentitySpoofRejectsCallerAssertedUserMismatch(t *testing.T) {
	tests := []struct {
		name          string
		authenticated string
		header        string
		wantSpoofed   bool
	}{
		{name: "header omitted", authenticated: "user-1"},
		{name: "matching internal id", authenticated: "user-1", header: "user-1"},
		{name: "different user", authenticated: "user-1", header: "user-2", wantSpoofed: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/agent/context/v1/browse", nil)
			if test.header != "" {
				req.Header.Set("X-User-Id", test.header)
			}
			spoofed, header := checkIdentitySpoof(req, test.authenticated)
			if spoofed != test.wantSpoofed || header != test.header {
				t.Fatalf("checkIdentitySpoof() = (%v, %q), want (%v, %q)", spoofed, header, test.wantSpoofed, test.header)
			}
		})
	}
}

func TestAuthMiddlewareRejectsSpoofedUserOnContextV1Routes(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{
		DisableMiddleware: true,
		HookUserId:        "user-1",
	}}}

	svcCtx.Config.Mode = "dev"
	for _, path := range []string{
		"/api/agent/context/v1/browse",
		"/api/agent/context/v1/read",
	} {
		path := path
		t.Run(path, func(t *testing.T) {
			tests := []struct {
				name       string
				header     string
				wantStatus int
				wantNext   bool
			}{
				{name: "header omitted", wantStatus: http.StatusNoContent, wantNext: true},
				{name: "matching authenticated user", header: "user-1", wantStatus: http.StatusNoContent, wantNext: true},
				{name: "different user rejected", header: "user-2", wantStatus: http.StatusForbidden},
			}

			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					nextCalled := false
					handler := NewAuthMiddleware(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
						nextCalled = true
						if userID, _ := r.Context().Value(ctxkey.UserIDKey).(string); userID != "user-1" {
							t.Fatalf("authenticated user=%q, want user-1", userID)
						}
						w.WriteHeader(http.StatusNoContent)
					})
					req := httptest.NewRequest(http.MethodPost, path, nil)
					if test.header != "" {
						req.Header.Set("X-User-Id", test.header)
					}
					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, req)

					if rec.Code != test.wantStatus || nextCalled != test.wantNext {
						t.Fatalf("status=%d nextCalled=%v, want status=%d nextCalled=%v body=%s", rec.Code, nextCalled, test.wantStatus, test.wantNext, rec.Body.String())
					}
				})
			}
		})
	}
}
