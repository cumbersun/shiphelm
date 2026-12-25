package vibe

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestVibeHandlerFailClosedWhenSecretEmpty(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "vibe-state.json"))
	mux := http.NewServeMux()
	NewHandlerWithOrigins(store, "", []string{"http://localhost:5173"}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	endpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/vibe/hook", `{"tool":"claude","event":"session_start","sessionId":"s1"}`},
		{http.MethodGet, "/api/vibe/snapshot", ""},
		{http.MethodPost, "/api/vibe/approvals/req-1/decide", `{"decision":"allow"}`},
		{http.MethodPost, "/api/vibe/auto-approve", `{"enabled":true}`},
		{http.MethodPost, "/api/vibe/poller", `{"enabled":false}`},
		{http.MethodGet, "/api/vibe/ws", ""},
	}

	for _, ep := range endpoints {
		t.Run(ep.method+" "+ep.path, func(t *testing.T) {
			req, err := http.NewRequest(ep.method, srv.URL+ep.path, strings.NewReader(ep.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("empty secret must fail closed with 401, got %d", resp.StatusCode)
			}
		})
	}
}

func TestVibeHandlerEnforcesSecretAndExactWSOrigin(t *testing.T) {
	const secret = "vibe-test-secret-token"
	store := NewStore(filepath.Join(t.TempDir(), "vibe-state.json"))
	mux := http.NewServeMux()
	NewHandlerWithOrigins(store, secret, []string{"https://app.example:8443"}).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Wrong bearer token -> 401
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/vibe/snapshot", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong bearer got %d, want 401", resp.StatusCode)
	}

	// Valid bearer token -> 200
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/vibe/snapshot", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err = srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid bearer got %d, want 200", resp.StatusCode)
	}

	// WS with untrusted origins (subdomain / port / scheme mismatch) -> 403 even with valid token
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/vibe/ws?token=" + secret
	for _, badOrigin := range []string{
		"https://sub.app.example:8443",
		"https://app.example:8444",
		"http://app.example:8443",
		"https://evil.example",
	} {
		hdr := http.Header{"Origin": []string{badOrigin}}
		conn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
		if err == nil {
			conn.Close()
			t.Fatalf("untrusted WS origin %q was accepted", badOrigin)
		}
		if wsResp == nil || wsResp.StatusCode != http.StatusForbidden {
			t.Fatalf("untrusted WS origin %q got resp=%v err=%v, want 403", badOrigin, wsResp, err)
		}
	}

	// WS with exact matching origin + valid token -> succeeds
	hdr := http.Header{"Origin": []string{"https://app.example:8443"}}
	conn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("exact WS origin failed: resp=%v err=%v", wsResp, err)
	}
	conn.Close()
}
