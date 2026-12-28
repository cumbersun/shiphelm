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
		{"test default", "test", "https://test.example.com", nil, 403},
		{"pre default", "pre", "https://pre.example.com", nil, 403},
		{"production default", "pro", "https://prod.example.com", nil, 403},
		{"trusted environments shared", "pro", "https://test.example.com", nil, 403},
		{"localhost dev", "dev", "http://localhost:5181", nil, 204},
		{"loopback dev", "dev", "http://127.0.0.1:5181", nil, 204},
		{"localhost test rejected", "test", "http://localhost:5181", nil, 403},
		{"localhost production rejected", "pro", "http://localhost:5181", []string{"http://localhost:5181"}, 403},
		{"ipv6 production rejected", "pro", "http://[::1]:5181", []string{"http://[::1]:5181"}, 403},
		{"additional origin", "test", "https://console.example", []string{"https://console.example"}, 204},
		{"additional local dev port", "dev", "http://localhost:5182", []string{"http://localhost:5182"}, 204},
		{"unconfigured local port", "dev", "http://localhost:5182", nil, 403},
		{"http downgrade", "test", "http://test.example.com", nil, 403},
		{"unexpected port", "test", "https://test.example.com:8443", nil, 403},
		{"suffix spoof", "test", "https://test.example.com.evil.example", nil, 403},
		{"unknown origin", "dev", "https://evil.example", nil, 403},
		{"missing origin", "test", "", nil, 403},
		{"opaque origin", "test", "null", nil, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
				r := httptest.NewRequest(method, "https://spoof.example/api/console/members", nil)
				r.Header.Set("Origin", tc.origin)
				r.Header.Set("X-Forwarded-Host", "test.example.com")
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
