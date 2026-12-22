package providersetup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSetupHTTPBindsSessionToProviderOriginAndBoot(t *testing.T) {
	m, _, _ := managerFixture(t, &fakeDriver{})
	now := time.Now()
	config := HTTPConfig{UserID: "user-1", GatewayID: "gateway-1", Origins: []string{"https://app.example.com", "https://other.example.com"}, Now: func() time.Time { return now }, VerifyTicket: func(_ context.Context, ticket, provider, origin string) (Grant, error) {
		if ticket != "one-use-ticket" {
			return Grant{}, setupError("invalid_setup_ticket")
		}
		return Grant{UserID: "user-1", GatewayID: "gateway-1", Provider: provider, Origin: origin}, nil
	}}
	h := NewHTTPHandler(m, config)
	request := func(handler http.Handler, method, path, token, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:18082/api/execution/v1/provider-setup"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:3333"
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	w := request(h, "POST", "/session", "one-use-ticket", "https://app.example.com", `{"provider":"codex"}`)
	var response struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Data.Token) != 43 {
		t.Fatalf("session status=%d", w.Code)
	}
	token := response.Data.Token
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("cache enabled")
	}
	if got := request(h, "GET", "/providers/codex", token, "https://app.example.com", ""); got.Code != 200 {
		t.Fatalf("snapshot=%d", got.Code)
	}
	if got := request(h, "GET", "/providers/cursor", token, "https://app.example.com", ""); got.Code != 403 {
		t.Fatalf("cross-provider=%d", got.Code)
	}
	if got := request(h, "GET", "/providers/codex", token, "https://other.example.com", ""); got.Code != 401 {
		t.Fatalf("cross-origin=%d", got.Code)
	}
	if got := request(h, "GET", "/providers/codex?token="+token, token, "https://app.example.com", ""); got.Code != 403 {
		t.Fatalf("query credentials=%d", got.Code)
	}
	if got := request(NewHTTPHandler(m, config), "GET", "/providers/codex", token, "https://app.example.com", ""); got.Code != 401 {
		t.Fatalf("old boot token=%d", got.Code)
	}
	w = request(h, "POST", "/providers/codex/jobs", token, "https://app.example.com", `{"action":"check","client_request_id":"`+uuid.NewString()+`"}`)
	if w.Code != 202 {
		t.Fatalf("start=%d %s", w.Code, w.Body.String())
	}
	now = now.Add(16 * time.Minute)
	if got := request(h, "GET", "/providers/codex", token, "https://app.example.com", ""); got.Code != 401 {
		t.Fatalf("expired=%d", got.Code)
	}
}

func TestSetupHTTPRejectsNonLoopbackAndUntrustedHost(t *testing.T) {
	m, _, _ := managerFixture(t, &fakeDriver{})
	h := NewHTTPHandler(m, HTTPConfig{Origins: []string{"https://app.example.com"}})
	for _, tc := range []struct{ host, remote, origin string }{{"127.0.0.1:18082", "10.0.0.1:1000", "https://app.example.com"}, {"evil.example:18082", "127.0.0.1:1000", "https://app.example.com"}, {"127.0.0.1:18082", "127.0.0.1:1000", "null"}} {
		r := httptest.NewRequest("OPTIONS", "http://"+tc.host+"/api/execution/v1/provider-setup/session", nil)
		r.RemoteAddr = tc.remote
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("boundary=%+v status=%d", tc, w.Code)
		}
	}
}
