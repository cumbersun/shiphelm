package middleware

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConsoleAuthNeverUsesHookOrHeaders(t *testing.T) {
	for _, sc := range []*svc.ServiceContext{nil, {Config: config.Config{}}} {
		for _, header := range []string{"X-User-Id", "Authorization"} {
			r := httptest.NewRequest("GET", "/api/console/me", nil)
			r.Header.Set(header, "forged")
			w := httptest.NewRecorder()
			called := false
			NewConsoleAuthMiddleware(sc)(func(http.ResponseWriter, *http.Request) { called = true })(w, r)
			if called || w.Code != 503 {
				t.Fatalf("must fail closed got %d called=%v", w.Code, called)
			}
		}
	}
}

type consoleTestCenter struct {
	auth.Center
	fail bool
}

func (c consoleTestCenter) VerifyToken(context.Context, string) (string, string, string, error) {
	if c.fail {
		return "", "", "", errors.New("session expired")
	}
	return "test-user", "session", "11111111-1111-4111-8111-111111111111", nil
}
func (consoleTestCenter) RefreshSession(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}

type consoleTestUsers struct {
	model.UsersModel
	status string
}

func (u consoleTestUsers) FindOne(context.Context, string) (*model.Users, error) {
	return &model.Users{Id: "11111111-1111-4111-8111-111111111111", Status: u.status}, nil
}
func TestConsoleVerifiedCookieAndAccount(t *testing.T) {
	cases := []struct {
		name                       string
		cookie, spoof, fail, debug bool
		status                     string
		want                       int
	}{
		{"verified", true, false, false, false, "ACTIVE", 204},
		{"no cookie ignores bearer", false, false, false, false, "ACTIVE", 401},
		{"expired", true, false, true, false, "ACTIVE", 401},
		{"spoof", true, true, false, false, "ACTIVE", 403},
		{"disabled", true, false, false, false, "DISABLED", 403},
		{"debug auth rejected", true, false, false, true, "ACTIVE", 503},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc := &svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true, HookUserId: "spoof", SSO: config.AuthSSO{Debug: tc.debug}}}, AuthCenter: consoleTestCenter{fail: tc.fail}}
			sc.UsersModel = consoleTestUsers{status: tc.status}
			r := httptest.NewRequest("GET", "/api/console/me", nil)
			r.Header.Set("Authorization", "Bearer inspection-forged")
			if tc.cookie {
				r.AddCookie(&http.Cookie{Name: "aicp_token", Value: "verified-by-fake-dependency"})
			}
			if tc.spoof {
				r.Header.Set("X-User-Id", "spoof")
			}
			w := httptest.NewRecorder()
			NewConsoleAuthMiddleware(sc)(func(w http.ResponseWriter, r *http.Request) {
				if r.Context().Value(ctxkey.UserIDKey) != "11111111-1111-4111-8111-111111111111" {
					t.Fatal("untrusted identity")
				}
				w.WriteHeader(204)
			})(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d", w.Code, tc.want)
			}
		})
	}
}

func TestConsoleLocalHook(t *testing.T) {
	for _, tc := range []struct {
		name, mode, remote, hook, header string
		disabled                         bool
		want                             int
	}{
		{"local", "dev", "127.0.0.1:1234", "11111111-1111-4111-8111-111111111111", "", true, 204},
		{"ipv6 local", "dev", "[::1]:1234", "11111111-1111-4111-8111-111111111111", "", true, 204},
		{"production", "pro", "127.0.0.1:1234", "11111111-1111-4111-8111-111111111111", "", true, 503},
		{"test", "test", "127.0.0.1:1234", "11111111-1111-4111-8111-111111111111", "", true, 503},
		{"pre", "pre", "127.0.0.1:1234", "11111111-1111-4111-8111-111111111111", "", true, 503},
		{"remote", "dev", "10.1.1.1:1234", "11111111-1111-4111-8111-111111111111", "", true, 503},
		{"switch off", "dev", "127.0.0.1:1234", "11111111-1111-4111-8111-111111111111", "", false, 503},
		{"no hook", "dev", "127.0.0.1:1234", "", "", true, 503},
		{"spoof", "dev", "127.0.0.1:1234", "11111111-1111-4111-8111-111111111111", "other", true, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := &svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: tc.disabled, HookUserId: tc.hook}}}
			sc.Config.Mode = tc.mode
			r := httptest.NewRequest("GET", "http://localhost/api/console/me", nil)
			r.RemoteAddr = tc.remote
			r.Header.Set("X-User-Id", tc.header)
			w := httptest.NewRecorder()
			NewConsoleAuthMiddleware(sc)(func(w http.ResponseWriter, r *http.Request) {
				if r.Context().Value(ctxkey.UserIDKey) != tc.hook {
					t.Fatal("wrong hook identity")
				}
				w.WriteHeader(204)
			})(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d", w.Code, tc.want)
			}
		})
	}
}

func TestConsoleHarnessVerifierAcceptsLiveBearerOnlyAtItsFixedPath(t *testing.T) {
	for _, path := range []string{"/api/console/harness/identity", "/api/console/me", "/api/console/members"} {
		sc := &svc.ServiceContext{AuthCenter: consoleTestCenter{}}
		sc.UsersModel = consoleTestUsers{status: "ACTIVE"}
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer verified-by-fake-dependency")
		out := httptest.NewRecorder()
		NewConsoleAuthMiddleware(sc)(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })(out, req)
		want := 401
		if path == "/api/console/harness/identity" {
			want = 204
		}
		if out.Code != want {
			t.Fatalf("path=%s status=%d want=%d", path, out.Code, want)
		}
	}
}
