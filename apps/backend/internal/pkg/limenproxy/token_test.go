package limenproxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveCodriveTokenPrefersDebugToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: "aicp_token", Value: "cookie-token"})
	got := ResolveCodriveToken(r, "debug-token", "aicp_token")
	if got != "debug-token" {
		t.Fatalf("ResolveCodriveToken() = %q, want debug-token", got)
	}
}

func TestResolveCodriveTokenReadsCookie(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: "aicp_token", Value: " cookie-token "})
	got := ResolveCodriveToken(r, "", "")
	if got != "cookie-token" {
		t.Fatalf("ResolveCodriveToken() = %q, want cookie-token", got)
	}
}

func TestResolveCodriveTokenEmptyWithoutRequestOrCookie(t *testing.T) {
	if got := ResolveCodriveToken(nil, "", "aicp_token"); got != "" {
		t.Fatalf("nil request = %q", got)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if got := ResolveCodriveToken(r, "", "aicp_token"); got != "" {
		t.Fatalf("missing cookie = %q", got)
	}
}
