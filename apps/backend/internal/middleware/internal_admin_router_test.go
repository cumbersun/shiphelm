package middleware

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
	zerohandler "github.com/zeromicro/go-zero/rest/handler"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestInternalAdminRouterPreservesAuthenticationAndOtherProtocols(t *testing.T) {
	const secret = "synthetic-router-admin-secret"
	s := &svc.ServiceContext{Config: config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: secret}}}
	router := NewInternalAdminRouter()
	guarded := NewInternalAdminAuthMiddleware(s)(func(w http.ResponseWriter, r *http.Request) {
		if pathvar.Vars(r)["id"] != "sample" {
			t.Error("default router path variables were lost")
		}
		if strings.Contains(fmt.Sprint(r.Context()), secret) {
			t.Error("request context contains the plaintext credential")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if err := router.Handle(http.MethodPost, "/internal/v1/admin/:id", guarded); err != nil {
		t.Fatal(err)
	}
	if err := router.Handle(http.MethodGet, "/internal/v1/ping", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer protocol-token" || r.Header.Get("Upgrade") != "websocket" {
			t.Error("unrelated protocol headers were changed")
		}
		w.WriteHeader(http.StatusNoContent)
	})); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, method, path string
		values             []string
		want               int
	}{
		{"valid", "POST", "/internal/v1/admin/sample", []string{secret}, 204},
		{"missing", "POST", "/internal/v1/admin/sample", nil, 401},
		{"blank", "POST", "/internal/v1/admin/sample", []string{" \t"}, 401},
		{"wrong", "POST", "/internal/v1/admin/sample", []string{"wrong"}, 401},
		{"duplicate", "POST", "/internal/v1/admin/sample", []string{secret, secret}, 401},
		{"unrelated route without token", "GET", "/internal/v1/ping", nil, 204},
		{"unrelated route with token", "GET", "/internal/v1/ping", []string{secret}, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, nil)
			for _, value := range tc.values {
				r.Header.Add(internalAdminTokenHeader, value)
			}
			r.Header.Set("Authorization", "Bearer protocol-token")
			r.Header.Set("Upgrade", "websocket")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.want, w.Body.String())
			}
			if len(r.Header.Values(internalAdminTokenHeader)) != 0 {
				t.Fatal("original request retains the credential")
			}
		})
	}
}

func TestInternalAdminRouterProtectsNativeEarlyRejectionLogs(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		t.Run(fmt.Sprintf("verbose=%t", verbose), func(t *testing.T) {
			const secret = "synthetic-admin-secret-on-concurrency-rejection"
			var output bytes.Buffer
			logx.SetWriter(logx.NewWriter(&output))
			defer logx.Reset()
			entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			s := &svc.ServiceContext{Config: config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: secret}}}
			guarded := NewInternalAdminAuthMiddleware(s)(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				close(entered)
				<-release
				w.WriteHeader(http.StatusNoContent)
			})
			var h http.Handler = zerohandler.MaxConnsHandler(1)(guarded)
			if verbose {
				h = zerohandler.DetailedLogHandler(h)
			} else {
				h = zerohandler.LogHandler(h)
			}
			router := NewInternalAdminRouter()
			if err := router.Handle(http.MethodPost, "/internal/v1/admin", h); err != nil {
				t.Fatal(err)
			}
			first := httptest.NewRequest(http.MethodPost, "/internal/v1/admin", nil)
			first.Header.Set(internalAdminTokenHeader, secret)
			firstResponse := httptest.NewRecorder()
			go func() {
				router.ServeHTTP(firstResponse, first)
				close(done)
			}()
			select {
			case <-entered:
			case <-done:
				t.Fatalf("valid credential never reached handler: %d", firstResponse.Code)
			case <-time.After(5 * time.Second):
				close(release)
				t.Fatal("first request did not enter handler")
			}
			second := httptest.NewRequest(http.MethodPost, "/internal/v1/admin", nil)
			second.Header.Set(internalAdminTokenHeader, secret)
			secondResponse := httptest.NewRecorder()
			router.ServeHTTP(secondResponse, second)
			close(release)
			<-done
			if secondResponse.Code != http.StatusServiceUnavailable || calls.Load() != 1 || firstResponse.Code != http.StatusNoContent {
				t.Fatalf("first=%d second=%d calls=%d", firstResponse.Code, secondResponse.Code, calls.Load())
			}
			if output.Len() == 0 || strings.Contains(output.String(), secret) {
				t.Fatal("native rejection log is missing or contains the admin credential")
			}
			if second.Header.Get(internalAdminTokenHeader) != "" {
				t.Fatal("rejected request retains the admin credential")
			}
		})
	}
}

func TestInternalAdminRouterProtectsUnmatchedRouteLogs(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		t.Run(fmt.Sprintf("verbose=%t", verbose), func(t *testing.T) {
			const secret = "synthetic-admin-secret-on-unmatched-route"
			var output bytes.Buffer
			logx.SetWriter(logx.NewWriter(&output))
			defer logx.Reset()
			router := NewInternalAdminRouter()
			if err := router.Handle(http.MethodPost, "/internal/v1/admin", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})); err != nil {
				t.Fatal(err)
			}
			loggedError := func(code int) http.Handler {
				h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get(internalAdminTokenHeader) != "" {
						t.Error("unmatched route handler sees the admin credential")
					}
					w.WriteHeader(code)
				})
				if verbose {
					return zerohandler.DetailedLogHandler(h)
				}
				return zerohandler.LogHandler(h)
			}
			router.SetNotFoundHandler(loggedError(http.StatusNotFound))
			router.SetNotAllowedHandler(loggedError(http.StatusMethodNotAllowed))
			for _, tc := range []struct {
				path string
				want int
			}{{"/internal/v1/missing", 404}, {"/internal/v1/admin", 405}} {
				r := httptest.NewRequest(http.MethodGet, tc.path, nil)
				r.Header.Set(internalAdminTokenHeader, secret)
				w := httptest.NewRecorder()
				router.ServeHTTP(w, r)
				if w.Code != tc.want || r.Header.Get(internalAdminTokenHeader) != "" {
					t.Fatalf("unmatched route status=%d want=%d, credentialRemoved=%t", w.Code, tc.want, r.Header.Get(internalAdminTokenHeader) == "")
				}
			}
			if output.Len() == 0 || strings.Contains(output.String(), secret) {
				t.Fatal("unmatched route log is missing or contains the admin credential")
			}
		})
	}
}

func TestInternalAdminRouterProtectsTimeoutLogs(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		t.Run(fmt.Sprintf("verbose=%t", verbose), func(t *testing.T) {
			const secret = "synthetic-admin-secret-on-timeout"
			var output bytes.Buffer
			logx.SetWriter(logx.NewWriter(&output))
			defer logx.Reset()
			release, done := make(chan struct{}), make(chan struct{})
			s := &svc.ServiceContext{Config: config.Config{InternalAdmin: config.InternalAdminConf{ServiceToken: secret}}}
			guarded := NewInternalAdminAuthMiddleware(s)(func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				<-r.Context().Done()
				<-release
				w.WriteHeader(http.StatusNoContent)
			})
			var h http.Handler = zerohandler.TimeoutHandler(10 * time.Millisecond)(guarded)
			if verbose {
				h = zerohandler.DetailedLogHandler(h)
			} else {
				h = zerohandler.LogHandler(h)
			}
			router := NewInternalAdminRouter()
			if err := router.Handle(http.MethodPost, "/internal/v1/admin", h); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodPost, "/internal/v1/admin", nil)
			r.Header.Set(internalAdminTokenHeader, secret)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			close(release)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatalf("valid credential did not reach timed handler: %d", w.Code)
			}
			if w.Code != http.StatusServiceUnavailable || output.Len() == 0 || strings.Contains(output.String(), secret) {
				t.Fatal("timeout response or credential-free HTTP logging is incorrect")
			}
			if r.Header.Get(internalAdminTokenHeader) != "" {
				t.Fatal("timed-out request retains the credential")
			}
		})
	}
}
