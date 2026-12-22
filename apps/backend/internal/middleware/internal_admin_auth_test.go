package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
	zerohandler "github.com/zeromicro/go-zero/rest/handler"
)

func TestInternalAdminAuthBoundary(t *testing.T) {
	const credential = "synthetic-admin-token"
	configured := func(token string) *svc.ServiceContext {
		return &svc.ServiceContext{Config: config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: token}}}
	}
	dev := configured("")
	dev.Config.Mode = "dev"
	dev.Config.Auth.DisableMiddleware = true
	dev.Config.Auth.HookUserId = "local-admin"
	for _, tc := range []struct {
		name    string
		service *svc.ServiceContext
		values  []string
		want    int
		code    string
	}{
		{"nil service", nil, []string{credential}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"missing config", configured(""), []string{credential}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"blank config", configured(" \t"), []string{credential}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"dev cannot bypass", dev, []string{credential}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"encrypted config", configured("ENC(synthetic-ciphertext)"), []string{"ENC(synthetic-ciphertext)"}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"empty encrypted config", configured("ENC()"), []string{"ENC()"}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"unclosed encrypted config", configured("ENC("), []string{"ENC("}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"padded encrypted config", configured(" \tENC(synthetic-ciphertext) \n"), []string{"ENC(synthetic-ciphertext)"}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"lowercase encrypted config", configured("enc(synthetic-ciphertext)"), []string{"enc(synthetic-ciphertext)"}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"embedded encrypted config", configured("prefix-EnC(synthetic-ciphertext)-suffix"), []string{"prefix-EnC(synthetic-ciphertext)-suffix"}, 503, "INTERNAL_ADMIN_AUTH_UNAVAILABLE"},
		{"missing header", configured(credential), nil, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
		{"blank header", configured(credential), []string{" \t"}, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
		{"wrong token", configured(credential), []string{"synthetic-wrong-token"}, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
		{"encrypted header cannot authorize", configured(credential), []string{"ENC(synthetic-ciphertext)"}, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
		{"duplicate same", configured(credential), []string{credential, credential}, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
		{"duplicate different", configured(credential), []string{credential, "wrong"}, 401, "INTERNAL_ADMIN_UNAUTHORIZED"},
		{"valid token", configured(credential), []string{credential}, 204, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/internal/v1/inspection/users/test-key", nil)
			for _, token := range tc.values {
				req.Header.Add("X-Internal-Admin-Token", token)
			}
			// Neither platform identity nor another service's credential is an admin credential.
			req.Header.Set("Authorization", "Bearer "+credential)
			req.Header.Set("X-Service-Token", credential)
			req.Header.Set("X-User-Id", "administrator")
			req.Header.Set("X-Request-Id", "safe-request-id")
			called := false
			rec := httptest.NewRecorder()
			NewInternalAdminAuthMiddleware(tc.service)(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Header.Get("X-Internal-Admin-Token") != "" {
					t.Error("admin token reaches downstream")
				}
				if r.Header.Get("X-Request-Id") != "safe-request-id" {
					t.Error("request metadata was lost")
				}
				w.WriteHeader(http.StatusNoContent)
			})(rec, req)
			if rec.Code != tc.want || called != (tc.want == 204) {
				t.Fatalf("status=%d called=%v", rec.Code, called)
			}
			if len(req.Header.Values("X-Internal-Admin-Token")) != 0 {
				t.Fatal("outer logger request retains admin token")
			}
			if tc.code != "" {
				var body struct {
					Code string `json:"code"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if body.Code != tc.code {
					t.Fatalf("code=%q want=%q", body.Code, tc.code)
				}
				if strings.Contains(rec.Body.String(), credential) {
					t.Fatal("response contains credential")
				}
			}
		})
	}
}

func TestInternalAdminAuthUsesCurrentConfiguration(t *testing.T) {
	s := &svc.ServiceContext{Config: config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: "old-token"}}}
	handler := NewInternalAdminAuthMiddleware(s)(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	call := func(token string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/internal/v1/inspection/users/test-key", nil)
		req.Header.Set("X-Internal-Admin-Token", token)
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != want {
			t.Fatalf("status=%d want=%d", rec.Code, want)
		}
	}
	call("old-token", 204)
	s.SetLiveConfig(&config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: "new-token"}})
	call("old-token", 401)
	call("new-token", 204)
	s.SetLiveConfig(&config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: "ENC(synthetic-ciphertext)"}})
	call("new-token", 503)
	call("ENC(synthetic-ciphertext)", 503)
	s.SetLiveConfig(&config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: "new-token"}})
	call("new-token", 204)
	s.SetLiveConfig(&config.Config{})
	call("new-token", 503)
}

func TestInternalAdminAuthDoesNotLeakTokenToHTTPLogs(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		for _, configured := range []bool{false, true} {
			const secret = "synthetic-internal-admin-secret-never-log"
			var output bytes.Buffer
			logx.SetWriter(logx.NewWriter(&output))
			s := &svc.ServiceContext{}
			if configured {
				s.Config.InternalAdmin.ServiceToken = secret
			}
			guarded := NewInternalAdminAuthMiddleware(s)(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "synthetic downstream unavailable", 503)
			})
			var h http.Handler = zerohandler.LogHandler(guarded)
			if verbose {
				h = zerohandler.DetailedLogHandler(guarded)
			}
			req := httptest.NewRequest(http.MethodPut, "/internal/v1/inspection/users/test-key", nil)
			req.Header.Set("X-Internal-Admin-Token", secret)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			logx.Reset()
			if rec.Code != 503 {
				t.Fatalf("unexpected status: %d", rec.Code)
			}
			if output.Len() == 0 {
				t.Fatal("log probe did not capture an HTTP error log")
			}
			if strings.Contains(output.String(), secret) {
				t.Fatal("admin token leaked into HTTP log")
			}
		}
	}
}
