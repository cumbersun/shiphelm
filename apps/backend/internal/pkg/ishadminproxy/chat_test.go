package ishadminproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChatRoutesKeepLiveIdentityAndBoundedAssetPaths(t *testing.T) {
	const payload = `{"threadId":"thread","expert":"accepted","spaceId":"","after":12}`
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.Contains(r.URL.Path, "/assets/") {
			if r.Header.Get("Auth-Token") != "" {
				t.Error("static asset leaked user token")
			}
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, "export const ok = true")
		} else {
			body, _ := io.ReadAll(r.Body)
			if string(body) != payload || r.Header.Get("Auth-Token") != "verified" || r.Header.Get("X-CSRF-Token") != "csrf" {
				t.Error("conversation context changed")
			}
			io.WriteString(w, `{"events":[],"more":false}`)
		}
	}))
	defer upstream.Close()
	proxy, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified", nil })
	for _, path := range []string{"trial/threads", "trial/history", "trial/cancel"} {
		req := httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/"+path, strings.NewReader(payload))
		req.Header.Set("Origin", "https://codrive-test.example")
		req.Header.Set("X-CSRF-Token", "csrf")
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}
	for _, name := range []string{"script", "chat-css", "entry-AbC123-js", "KaTeX_Main-Regular-woff2"} {
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, httptest.NewRequest("GET", "https://codrive-test.example"+Prefix+"/assets/chat/"+name, nil))
		if rec.Code != 200 {
			t.Fatalf("asset %s: %d", name, rec.Code)
		}
	}
	before := calls
	for _, suffix := range []string{"../script", "entry.js", "nested/script", "script?token=bad", "%2e%2e%2fscript", "..", "credentials-json"} {
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, httptest.NewRequest("GET", "https://codrive-test.example"+Prefix+"/assets/chat/"+suffix, nil))
		if rec.Code != 404 {
			t.Errorf("invalid asset %s: %d", suffix, rec.Code)
		}
	}
	if calls != before {
		t.Error("invalid path contacted upstream")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/assets/chat/script", nil)
	proxy.ServeHTTP(rec, req)
	if rec.Code != 405 {
		t.Fatalf("asset mutation: %d", rec.Code)
	}
	noAuth, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "", "", nil })
	rec = httptest.NewRecorder()
	noAuth.ServeHTTP(rec, httptest.NewRequest("GET", "https://codrive-test.example"+Prefix+"/assets/chat/script", nil))
	if rec.Code != 401 {
		t.Fatalf("anonymous asset: %d", rec.Code)
	}
}
