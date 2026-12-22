package maintenance

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestManagementOriginAndNonce(t *testing.T) {
	calls := 0
	h := NewHandler([]string{"https://app.test"}, func(Request) (*Job, error) { calls++; return &Job{Status: "running"}, nil })
	for _, origin := range []string{"https://evil.test", "null", ""} {
		r := httptest.NewRequest("GET", "http://127.0.0.1/api/gateway/maintenance", nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("origin %q got %d", origin, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1/api/gateway/maintenance", strings.NewReader(`{"action":"update"}`))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("Origin", "https://app.test")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 || calls != 0 {
		t.Fatal("unguarded mutation")
	}
	r.Header.Set("Authorization", "Bearer "+h.nonce)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || calls != 1 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestManagementRejectsRemotePeerAndMIMEPrefix(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	calls := 0
	h := NewHandler([]string{"https://app.test"}, func(Request) (*Job, error) { calls++; return &Job{Status: "running"}, nil })
	for _, tc := range []struct {
		name, method, remote, contentType string
		want                              int
	}{
		{"remote-handshake", "GET", "192.0.2.1:1000", "", 403},
		{"forwarded-peer", "POST", "192.0.2.1:1000", "application/json", 403},
		{"MIME-prefix", "POST", "127.0.0.1:1000", "application/jsonp", 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "http://localhost:18082/api/gateway/maintenance", strings.NewReader(`{"action":"update"}`))
			r.RemoteAddr = tc.remote
			r.Header.Set("Origin", "https://app.test")
			r.Header.Set("Content-Type", tc.contentType)
			r.Header.Set("Authorization", "Bearer "+h.nonce)
			r.Header.Set("X-Forwarded-For", "127.0.0.1")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("rejected requests started %d maintenance jobs", calls)
	}
}
