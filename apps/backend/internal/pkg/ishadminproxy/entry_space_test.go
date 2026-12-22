package ishadminproxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEntrySpaceIsAValidatedPageHintNotAnUpstreamQuery(t *testing.T) {
	const space = "17c767e4-b8a7-4aab-ae92-8c013cab560b"
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.RawQuery != "" || r.Header.Get("Auth-Token") != "" {
			t.Error("page leaked context or credential to its asset request")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	proxy, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified-session", nil })
	for _, tc := range []struct {
		path   string
		status int
	}{
		{Prefix + "/?spaceId=" + space, 204},
		{Prefix + "?spaceId=" + space, 204},
		{Prefix + "/?spaceId=not-a-space", 404},
		{Prefix + "/?spaceId=" + space + "&spaceId=" + space, 404},
		{Prefix + "/?spaceId=" + space + "&token=forged", 404},
		{Prefix + "/api/me?spaceId=" + space, 404},
	} {
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://codrive-test.example"+tc.path, nil))
		if rec.Code != tc.status {
			t.Errorf("path=%s status=%d want=%d", tc.path, rec.Code, tc.status)
		}
	}
	if calls != 2 {
		t.Errorf("upstream calls=%d", calls)
	}
}
