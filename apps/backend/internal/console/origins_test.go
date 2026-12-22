package console

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConsoleOriginPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, mode, origin string
		additional         []string
		want               int
	}{
		{"test default", "test", "https://gate-codriver-test.gatexsecurity.com", nil, 204},
		{"pre default", "pre", "https://gate-codriver-pre.gatexsecurity.com", nil, 204},
		{"production default", "pro", "https://gate-codriver.gatexsecurity.com", nil, 204},
		{"trusted environments shared", "pro", "https://gate-codriver-test.gatexsecurity.com", nil, 204},
		{"localhost dev", "dev", "http://localhost:5181", nil, 204},
		{"loopback dev", "dev", "http://127.0.0.1:5181", nil, 204},
		{"localhost test rejected", "test", "http://localhost:5181", nil, 403},
		{"localhost production rejected", "pro", "http://localhost:5181", []string{"http://localhost:5181"}, 403},
		{"ipv6 production rejected", "pro", "http://[::1]:5181", []string{"http://[::1]:5181"}, 403},
		{"additional origin", "test", "https://console.example", []string{"https://console.example"}, 204},
		{"additional local dev port", "dev", "http://localhost:5182", []string{"http://localhost:5182"}, 204},
		{"unconfigured local port", "dev", "http://localhost:5182", nil, 403},
		{"http downgrade", "test", "http://gate-codriver-test.gatexsecurity.com", nil, 403},
		{"unexpected port", "test", "https://gate-codriver-test.gatexsecurity.com:8443", nil, 403},
		{"suffix spoof", "test", "https://gate-codriver-test.gatexsecurity.com.evil.example", nil, 403},
		{"unknown origin", "dev", "https://evil.example", nil, 403},
		{"missing origin", "test", "", nil, 403},
		{"opaque origin", "test", "null", nil, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
				r := httptest.NewRequest(method, "https://spoof.example/api/console/members", nil)
				r.Header.Set("Origin", tc.origin)
				r.Header.Set("X-Forwarded-Host", "gate-codriver-test.gatexsecurity.com")
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				SameOrigin(AllowedOrigins(tc.mode, tc.additional))(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })(w, r)
				if w.Code != tc.want {
					t.Errorf("%s: got %d, want %d", method, w.Code, tc.want)
				}
			}
		})
	}
}
