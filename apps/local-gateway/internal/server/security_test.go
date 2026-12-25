package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
)

func TestStartFailClosedOnInvalidConfigOrMissingSecret(t *testing.T) {
	t.Run("missing BackendURL fails closed without fallback", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		cfg := config.Default()
		cfg.SharedSecret = "test-secret-0123456789abcdef"
		err := Start(&cfg)
		if err == nil {
			t.Fatal("expected Start() to fail when BackendURL is empty")
		}
		if strings.Contains(err.Error(), "fulltrust") {
			t.Fatalf("unexpected enterprise fallback in error: %v", err)
		}
	})

	t.Run("non-loopback Host fails closed", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		cfg := config.Default()
		cfg.Host = "0.0.0.0"
		cfg.BackendURL = "http://127.0.0.1:9580"
		cfg.SharedSecret = "test-secret-0123456789abcdef"
		if err := Start(&cfg); err == nil {
			t.Fatal("expected Start() to reject non-loopback Host")
		}
	})

	t.Run("wildcard Origin fails closed", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		cfg := config.Default()
		cfg.BackendURL = "http://127.0.0.1:9580"
		cfg.AllowedOrigins = []string{"*"}
		cfg.SharedSecret = "test-secret-0123456789abcdef"
		if err := Start(&cfg); err == nil {
			t.Fatal("expected Start() to reject wildcard AllowedOrigins")
		}
	})

	t.Run("missing SharedSecret fails closed without leaking secret", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		cfg := config.Default()
		cfg.BackendURL = "http://127.0.0.1:9580"
		cfg.AllowedOrigins = []string{"http://localhost:5173"}
		cfg.SharedSecret = ""
		err := Start(&cfg)
		if !errors.Is(err, lifecycle.ErrMissingSharedSecret) {
			t.Fatalf("expected ErrMissingSharedSecret, got %v", err)
		}
	})
}

func TestCORSMiddlewareExactOriginAndNoWildcard(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	management := maintenance.NewHandler([]string{"https://app.example:8443"}, nil)
	h := gatewayHTTPHandler(mux, []string{"https://app.example:8443", "*"}, management, "test-secret")
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Exact origin match -> 200 + exact ACAO
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/health", nil)
	req.Header.Set("Origin", "https://app.example:8443")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "https://app.example:8443" {
		t.Fatalf("exact origin failed: status=%d acao=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

	// Invalid / mismatched origins (subdomain, port, scheme, wildcard, null) -> 403 and no ACAO
	for _, badOrigin := range []string{
		"https://sub.app.example:8443",
		"https://app.example.evil.test:8443",
		"https://app.example:8444",
		"https://app.example",
		"http://app.example:8443",
		"*",
		"null",
	} {
		for _, method := range []string{http.MethodGet, http.MethodOptions} {
			req, _ := http.NewRequest(method, srv.URL+"/api/health", nil)
			req.Header.Set("Origin", badOrigin)
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s origin=%q got %d, want 403", method, badOrigin, resp.StatusCode)
			}
			if acao := resp.Header.Get("Access-Control-Allow-Origin"); acao != "" {
				t.Errorf("%s origin=%q leaked ACAO=%q", method, badOrigin, acao)
			}
		}
	}

	// No Origin header (e.g., local curl probe) must NOT receive wildcard "*"
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/health", nil)
	resp, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("no-origin probe got %d, want 200", resp.StatusCode)
	}
	if acao := resp.Header.Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("no-origin request must not receive ACAO, got %q", acao)
	}
}

func TestGatewayHTTPHandlerEmptySecretRejectsNativeToggle(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/gateway/enable", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	management := maintenance.NewHandler([]string{"https://app.example"}, nil)
	srv := httptest.NewServer(gatewayHTTPHandler(mux, []string{"https://app.example"}, management, ""))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/gateway/enable", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer ")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("empty sharedSecret must fail closed with 403, got %d", resp.StatusCode)
	}
}
