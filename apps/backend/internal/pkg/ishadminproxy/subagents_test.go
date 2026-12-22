package ishadminproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSharedSubagentRoutesPreserveIdentityAndRequest(t *testing.T) {
	const payload = `{"name":"reviewer","revision":2,"spec":{"system_prompt":"原文\\r\\n"}}`
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if string(body) != payload || r.Header.Get("Auth-Username") != "alice" || r.Header.Get("Auth-Token") != "verified" || r.Header.Get("X-CSRF-Token") != "csrf" {
			t.Error("definition body or authenticated identity changed")
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()
	proxy, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified", nil })
	for _, action := range []string{"list", "read", "options", "history", "save", "refs", "archive", "restore", "applyPreview", "apply"} {
		req := httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/subagents/"+action, strings.NewReader(payload))
		req.Header.Set("Origin", "https://codrive-test.example")
		req.Header.Set("X-CSRF-Token", "csrf")
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("action=%s status=%d", action, rec.Code)
		}
	}
	before := calls
	for _, action := range []string{"delete", "execute", "applyPlan", "../secrets"} {
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/subagents/"+action, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("unlisted action=%s status=%d", action, rec.Code)
		}
	}
	if calls != before {
		t.Fatal("unlisted definition path reached upstream")
	}
}
