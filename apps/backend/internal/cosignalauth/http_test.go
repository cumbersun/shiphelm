// Tests browser consent and desktop token exchange at the HTTP boundary.
// @owner Codrive
package cosignalauth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPRejectsCrossOriginConsentAndInvalidToken(t *testing.T) {
	h := HTTP{Service: testService(t), UserID: func(r *http.Request) string { return "user-1" }}
	req := httptest.NewRequest("POST", "https://codrive.example/api/oauth/consent", strings.NewReader(`{"request_id":"request","allow":true}`))
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.Consent(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin consent status=%d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/api/oauth/token", strings.NewReader("grant_type=authorization_code&client_id=cosignal&code=bad&code_verifier=bad"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.Token(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_grant") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("credentials may be cached")
	}
}
