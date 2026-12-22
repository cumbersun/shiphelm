package browserws

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/conversation/attachments"
)

func TestLocalGatewayIdentity(t *testing.T) {
	h := NewFiles(nil, []string{"https://codrive.example"}, "")
	images, err := attachments.New(t.TempDir(), "user", "gateway-current")
	if err != nil {
		t.Fatal(err)
	}
	h.Images = images
	for _, test := range []struct {
		method, origin, remote string
		status                 int
	}{
		{"GET", "https://codrive.example", "127.0.0.1:1234", 200},
		{"POST", "https://codrive.example", "127.0.0.1:1234", 405},
		{"GET", "https://other.example", "127.0.0.1:1234", 403},
		{"GET", "https://codrive.example", "192.0.2.1:1234", 403},
	} {
		req := httptest.NewRequest(test.method, "/api/execution/v1/identity", nil)
		req.RemoteAddr = test.remote
		req.Header.Set("Origin", test.origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Fatalf("%+v: %d %s", test, rec.Code, rec.Body)
		}
		if rec.Code == 200 {
			var result struct{ Data map[string]string }
			if json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Data) != 1 || result.Data["gateway_id"] != "gateway-current" {
				t.Fatal(rec.Body)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("identity must not be cached")
			}
		}
	}
}
