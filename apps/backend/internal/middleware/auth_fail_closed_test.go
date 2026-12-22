package middleware

import (
	"database/sql"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthFailsClosedWithoutExplicitDevelopmentBypass(t *testing.T) {
	for _, mode := range []string{"", "test", "pre", "pro", "dev"} {
		for _, disabled := range []bool{false, true} {
			s := &svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: disabled, HookUserId: "user"}}}
			s.Config.Mode = mode
			for name, mw := range map[string]func(http.HandlerFunc) http.HandlerFunc{"web": NewAuthMiddleware(s), "agent": NewAgentMCPUserAuthMiddleware(s)} {
				t.Run(name+mode+map[bool]string{true: "bypass", false: "normal"}[disabled], func(t *testing.T) {
					reached := false
					w := httptest.NewRecorder()
					mw(func(w http.ResponseWriter, r *http.Request) { reached = true; w.WriteHeader(204) })(w, httptest.NewRequest("GET", "/api/requirements", nil))
					want := mode == "dev" && disabled
					if reached != want {
						t.Fatalf("reached=%v want=%v status=%d", reached, want, w.Code)
					}
				})
			}
		}
	}
}

func TestDisabledAccountCannotUseExistingPlatformSession(t *testing.T) {
	for _, status := range []string{"ACTIVE", "INACTIVE", "DISABLED", ""} {
		for _, deleted := range []bool{false, true} {
			users := &inspectionUsersFake{row: &model.Users{Id: "user", Status: status, DeletedAt: sql.NullTime{Valid: deleted}}}
			s := &svc.ServiceContext{AuthCenter: inspectionPlatformSession{userID: "user"}}
			s.UsersModel = users
			for _, mw := range []func(http.HandlerFunc) http.HandlerFunc{NewAuthMiddleware(s), NewAgentMCPUserAuthMiddleware(s)} {
				r := httptest.NewRequest("GET", "/api/user/me", nil)
				r.AddCookie(&http.Cookie{Name: "aicp_token", Value: "session"})
				w := httptest.NewRecorder()
				reached := false
				mw(func(w http.ResponseWriter, r *http.Request) { reached = true; w.WriteHeader(204) })(w, r)
				if reached != (status == "ACTIVE" && !deleted) {
					t.Fatalf("status=%s deleted=%v reached=%v response=%d", status, deleted, reached, w.Code)
				}
			}
		}
	}
}

func TestOrdinarySessionSecretsDoNotReachFrameworkLogs(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/user/me", nil)
	r.Header.Set("Authorization", "Bearer secret-session")
	r.Header.Set("Cookie", "aicp_token=secret-cookie")
	w := httptest.NewRecorder()
	NewAuthMiddleware(&svc.ServiceContext{})(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected downstream") })(w, r)
	if strings.Contains(r.Header.Get("Authorization"), "secret-session") || strings.Contains(r.Header.Get("Cookie"), "secret-cookie") {
		t.Fatal("credentials visible to outer logger")
	}
}
