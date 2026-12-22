package console

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestValidation(t *testing.T) {
	for _, query := range []string{"page=0", "pageSize=101", "role=owner", "status=ACTIVE", "actorId=bad", "action=unknown", "from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z"} {
		if _, err := parseFilters(httptest.NewRequest("GET", "/api/console/members?"+query, nil)); err == nil {
			t.Errorf("accepted %s", query)
		}
	}
	for _, body := range []string{`{"role":"member","admin":true}`, `{"role":"member"} {}`, `[]`} {
		r := httptest.NewRequest("PUT", "/", strings.NewReader(body))
		var in Mutation
		if err := decodeBody(httptest.NewRecorder(), r, &in); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
func TestSameOriginWriteGuard(t *testing.T) {
	next := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }
	for _, tc := range []struct {
		origin, contentType string
		want                int
	}{
		{"https://console.example", "application/json", 204},
		{"https://evil.example", "application/json", 403},
		{"", "application/json", 403},
		{"https://console.example", "text/plain", 415},
	} {
		r := httptest.NewRequest("POST", "http://spoof.example/api/console/members", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		SameOrigin([]string{"https://console.example"})(next)(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v got %d", tc, w.Code)
		}
	}
}
