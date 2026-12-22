package middleware

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/core/logx"
)

func TestConsoleHTTPLogKeepsOnlyMetadata(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusForbidden, http.StatusServiceUnavailable} {
			t.Run(fmt.Sprintf("verbose_%t/status_%d", verbose, status), func(t *testing.T) {
				var output bytes.Buffer
				logx.SetWriter(logx.NewWriter(&output))
				defer logx.Reset()
				req := httptest.NewRequest(http.MethodPost, "/api/console/members?cursor=synthetic-cursor", strings.NewReader("synthetic-request"))
				req.Header.Set("Authorization", "Bearer synthetic-bearer")
				req.Header.Set("Cookie", "aicp_token=synthetic-cookie")
				rec := httptest.NewRecorder()

				NewAgentSafeHTTPLogMiddleware(verbose)(func(w http.ResponseWriter, r *http.Request) {
					body, err := io.ReadAll(r.Body)
					if err != nil || string(body) != "synthetic-request" || r.Header.Get("Cookie") != "aicp_token=synthetic-cookie" || r.Header.Get("Authorization") != "Bearer synthetic-bearer" {
						t.Fatal("logger changed the request seen by the Console")
					}
					w.WriteHeader(status)
					_, _ = w.Write([]byte("synthetic-response"))
				})(rec, req)

				if rec.Code != status || rec.Body.String() != "synthetic-response" {
					t.Fatal("logger changed the Console response")
				}
				got := output.String()
				if strings.Contains(got, "synthetic-") || !strings.Contains(got, "route\":\"/api/console\"") || !strings.Contains(got, fmt.Sprintf("method=POST status=%d", status)) {
					t.Fatal("expected a Console HTTP log with method and status and no credentials or payload")
				}
			})
		}
	}
}

func TestAgentSafeHTTPLogNeverCapturesSecretsOrBugPayload(t *testing.T) {
	for _, management := range []bool{false, true} {
		var output bytes.Buffer
		logx.SetWriter(logx.NewWriter(&output))
		defer logx.Reset()
		target := "/api/agent/bugs:search"
		if management {
			target = "/api/agent/bug-read-credentials"
		}
		req := httptest.NewRequest("POST", target, strings.NewReader(`{"keyword":"private-query"}`))
		req.Header.Set("Authorization", "Bearer amcp-private-secret")
		req.Header.Set("X-Bug-Read-Token", "private-key")
		rec := httptest.NewRecorder()
		NewAgentSafeHTTPLogMiddleware(true)(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"secret":"amcp-issued-secret","description":"private-BUG-body"}`))
		})(rec, req)
		for _, value := range []string{"private-query", "amcp-private-secret", "private-key", "amcp-issued-secret", "private-BUG-body"} {
			if strings.Contains(output.String(), value) {
				t.Fatalf("sensitive value logged: %s", value)
			}
		}
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), "amcp-issued-secret") {
			t.Fatal("logging changed response")
		}
	}
}

func TestISHAdminHTTPLogKeepsOnlyMetadata(t *testing.T) {
	for _, verbose := range []bool{true, false} {
		for _, path := range []string{"/api/ish/admin", "/api/ish/admin/api/imports/preview", "/api/ish/admin/api/drafts/save", "/api/ish/admin/api/login"} {
			var output bytes.Buffer
			logx.SetWriter(logx.NewWriter(&output))
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"prompt":"private-expert-prompt","zipBase64":"private-package"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer private-user-session")
			req.Header.Set("Cookie", "__Host-ish_admin=private-admin-session")
			rec := httptest.NewRecorder()
			NewAgentSafeHTTPLogMiddleware(verbose)(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"prompt":"private-source-prompt"}`))
			})(rec, req)
			logx.Reset()
			for _, value := range []string{"private-expert-prompt", "private-package", "private-user-session", "private-admin-session", "private-source-prompt"} {
				if strings.Contains(output.String(), value) {
					t.Fatalf("management content entered HTTP log: verbose=%v path=%s", verbose, path)
				}
			}
			if !strings.Contains(output.String(), "agent private HTTP") || rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "private-source-prompt") {
				t.Fatal("metadata log or unchanged response missing")
			}
		}
	}
}
