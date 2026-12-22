package maintenance

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func guardedLegacyTestRequest(h *Handler) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "http://localhost:18082/api/chat", strings.NewReader(`{}`))
	r.RemoteAddr = "127.0.0.1:1000"
	r.Header.Set("Origin", "https://app.test")
	r.Header.Set("Authorization", "Bearer "+h.nonce)
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	return r
}

func TestLegacyRejectsUntrustedAddressAndDuplicateHeaders(t *testing.T) {
	h := NewHandler([]string{"https://app.test"}, nil)
	for _, tc := range []struct {
		name   string
		mutate func(*http.Request)
		code   int
	}{
		{"remote-peer", func(r *http.Request) { r.RemoteAddr = "192.0.2.1:1000"; r.Header.Set("X-Forwarded-For", "127.0.0.1") }, 403},
		{"missing-peer", func(r *http.Request) { r.RemoteAddr = "" }, 403},
		{"peer-hostname", func(r *http.Request) { r.RemoteAddr = "localhost:1000" }, 403},
		{"DNS-rebinding-host", func(r *http.Request) { r.Host = "127.0.0.1.evil.test:18082" }, 403},
		{"foreign-host", func(r *http.Request) { r.Host = "192.0.2.1:18082" }, 403},
		{"malformed-port", func(r *http.Request) { r.Host = "localhost:wrong" }, 403},
		{"duplicate-origin", func(r *http.Request) { r.Header.Add("Origin", "https://app.test") }, 403},
		{"duplicate-bearer", func(r *http.Request) { r.Header.Add("Authorization", "Bearer "+h.nonce) }, 403},
		{"combined-bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+h.nonce+", Bearer wrong") }, 403},
		{"duplicate-MIME", func(r *http.Request) { r.Header.Add("Content-Type", "text/plain") }, 415},
		{"wrong-method", func(r *http.Request) { r.Method = "DELETE" }, 405},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := guardedLegacyTestRequest(h)
			tc.mutate(r)
			called := false
			guard := h.GuardLegacy(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }), "test-native")
			w := httptest.NewRecorder()
			guard.ServeHTTP(w, r)
			if w.Code != tc.code || called {
				t.Fatalf("status=%d called=%v", w.Code, called)
			}
			if strings.Contains(w.Body.String(), h.nonce) || strings.Contains(w.Body.String(), "test-native") {
				t.Fatal("credential leaked in error")
			}
		})
	}
}

func TestLegacyReadScope(t *testing.T) {
	h := NewHandler([]string{"https://app.test"}, nil)
	for _, route := range []string{"/api/launch", "/api/workspace"} {
		for _, tc := range []struct {
			name   string
			mutate func(*http.Request)
			code   int
			called bool
		}{
			{"trusted-GET-without-nonce", func(*http.Request) {}, 202, true},
			{"POST-still-needs-nonce", func(r *http.Request) { r.Method = http.MethodPost }, 403, false},
			{"missing-origin", func(r *http.Request) { r.Header.Del("Origin") }, 403, false},
			{"foreign-origin", func(r *http.Request) { r.Header.Set("Origin", "https://evil.test") }, 403, false},
			{"null-origin", func(r *http.Request) { r.Header.Set("Origin", "null") }, 403, false},
			{"wildcard-origin", func(r *http.Request) { r.Header.Set("Origin", "*") }, 403, false},
			{"duplicate-origin", func(r *http.Request) { r.Header.Add("Origin", "https://app.test") }, 403, false},
			{"nonlocal-host", func(r *http.Request) { r.Host = "attacker.test:18082" }, 403, false},
			{"nonlocal-peer", func(r *http.Request) { r.RemoteAddr = "192.0.2.1:1234"; r.Header.Set("X-Forwarded-For", "127.0.0.1") }, 403, false},
			{"missing-peer", func(r *http.Request) { r.RemoteAddr = "" }, 403, false},
			{"trusted-GET-preflight", func(r *http.Request) {
				r.Method = http.MethodOptions
				r.Header.Set("Access-Control-Request-Method", "GET")
			}, 204, false},
			{"trusted-POST-preflight", func(r *http.Request) {
				r.Method = http.MethodOptions
				r.Header.Set("Access-Control-Request-Method", "POST")
			}, 204, false},
			{"foreign-preflight", func(r *http.Request) {
				r.Method = http.MethodOptions
				r.Header.Set("Access-Control-Request-Method", "GET")
				r.Header.Set("Origin", "https://evil.test")
			}, 403, false},
			{"unsupported-HEAD", func(r *http.Request) { r.Method = http.MethodHead }, 405, false},
		} {
			t.Run(route+"/"+tc.name, func(t *testing.T) {
				r := guardedLegacyTestRequest(h)
				r.URL.Path = route
				r.Method = http.MethodGet
				r.Header.Del("Authorization")
				tc.mutate(r)
				called := false
				guard := h.GuardLegacy(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					called = true
					w.WriteHeader(http.StatusAccepted)
				}), "test-native")
				w := httptest.NewRecorder()
				guard.ServeHTTP(w, r)
				if w.Code != tc.code || called != tc.called {
					t.Fatalf("status=%d called=%v; want status=%d called=%v", w.Code, called, tc.code, tc.called)
				}
			})
		}
	}
}

func TestLegacyLoopbackVariantsAndCredentialRemoval(t *testing.T) {
	h := NewHandler([]string{"https://app.test/"}, nil)
	for _, host := range []string{"localhost", "localhost:18082", "LOCALHOST:18082", "127.0.0.1:18082", "127.0.0.2", "[::1]:18082", "[::ffff:127.0.0.1]:18082"} {
		for _, remote := range []string{"127.0.0.1:1000", "[::1]:1000"} {
			r := guardedLegacyTestRequest(h)
			r.Host = host
			r.RemoteAddr = remote
			r.Header.Set("X-User-Id", "legacy-user")
			called := false
			guard := h.GuardLegacy(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Header.Get("Authorization") != "" || r.Header.Get("X-User-Id") != "legacy-user" {
					t.Error("credentials leaked or business identity changed")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != `{}` {
					t.Error("guard consumed or changed request body")
				}
				w.WriteHeader(202)
			}), "test-native")
			w := httptest.NewRecorder()
			guard.ServeHTTP(w, r)
			if w.Code != 202 || !called {
				t.Fatalf("host=%s peer=%s got=%d", host, remote, w.Code)
			}
			if r.Header.Get("Authorization") != "" {
				t.Fatal("original request retains capability")
			}
		}
	}
}

func TestLegacyNonceChangesForNewProcessHandler(t *testing.T) {
	previous := NewHandler([]string{"https://app.test"}, nil)
	current := NewHandler([]string{"https://app.test"}, nil)
	if previous.nonce == current.nonce {
		t.Fatal("new process reused browser capability")
	}
	r := guardedLegacyTestRequest(previous)
	w := httptest.NewRecorder()
	current.GuardLegacy(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("old process capability was accepted") }), "native").ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestLegacyUnconfiguredOriginsFailClosed(t *testing.T) {
	for _, origins := range [][]string{nil, {"*"}, {"null"}, {"https://*.test"}, {"https://app.test/path"}} {
		h := NewHandler(origins, nil)
		r := guardedLegacyTestRequest(h)
		w := httptest.NewRecorder()
		h.GuardLegacy(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unconfigured origin reached business") }), "").ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("origins=%v got=%d", origins, w.Code)
		}
	}
}

func TestLegacyNativeCapabilityOnlyAllowsPUTEnable(t *testing.T) {
	h := NewHandler([]string{"https://app.test"}, nil)
	for _, route := range []string{"/api/gateway/enable", "/api/chat", "/api/usage", "/api/usage/claude/login", "/api/launch", "/api/fs/ls", "/api/workspace", "/api/gateway/maintenance"} {
		for _, method := range []string{"PUT", "GET", "POST"} {
			r := guardedLegacyTestRequest(h)
			r.URL.Path = route
			r.Method = method
			r.Header.Del("Origin")
			r.Header.Set("Authorization", "Bearer test-native")
			called := false
			guard := h.GuardLegacy(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { called = true; w.WriteHeader(202) }), "test-native")
			w := httptest.NewRecorder()
			guard.ServeHTTP(w, r)
			want := route == "/api/gateway/enable" && method == "PUT"
			if called != want || (want && w.Code != 202) || (!want && w.Code != 403) {
				t.Errorf("%s %s status=%d called=%v", method, route, w.Code, called)
			}
		}
	}
	for _, variant := range []string{"empty-config", "wrong-secret", "browser-origin", "empty-origin-header", "foreign-peer", "wrong-MIME"} {
		r := guardedLegacyTestRequest(h)
		r.URL.Path = "/api/gateway/enable"
		r.Method = "PUT"
		r.Header.Del("Origin")
		r.Header.Set("Authorization", "Bearer test-native")
		secret := "test-native"
		switch variant {
		case "empty-config":
			secret = ""
		case "wrong-secret":
			r.Header.Set("Authorization", "Bearer wrong")
		case "browser-origin":
			r.Header.Set("Origin", "https://app.test")
		case "empty-origin-header":
			r.Header.Set("Origin", "")
		case "foreign-peer":
			r.RemoteAddr = "192.0.2.1:1000"
		case "wrong-MIME":
			r.Header.Set("Content-Type", "text/plain")
		}
		w := httptest.NewRecorder()
		h.GuardLegacy(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Fatal("invalid native capability reached business", variant)
		}), secret).ServeHTTP(w, r)
		if w.Code != 403 && w.Code != 415 {
			t.Fatal(variant, w.Code)
		}
	}
}
