package ishadminproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSkillLibraryRoutesPreserveIdentityAndOriginalRequest(t *testing.T) {
	const payload = `{"id":"shared-one","version":"fixed","draftId":"draft","draftRevision":2,"injectPrompt":false}`
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if string(body) != payload || r.Header.Get("Auth-Username") != "alice" || r.Header.Get("Auth-Token") != "verified" || r.Header.Get("X-CSRF-Token") != "csrf" {
			t.Error("Skill body or authenticated context changed")
		}
		if strings.HasSuffix(r.URL.Path, "/export") {
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="shared-one.zip"`)
			w.Write([]byte{0x50, 0x4b, 0, 255})
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()
	proxy, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified", nil })
	for _, action := range []string{"list", "read", "file", "inspect", "preview", "commit", "archive", "export", "applyPreview", "apply", "accessRead", "accessSave"} {
		req := httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/skills/"+action, strings.NewReader(payload))
		req.Header.Set("Origin", "https://codrive-test.example")
		req.Header.Set("X-CSRF-Token", "csrf")
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d", action, rec.Code)
		}
		if action == "export" && (rec.Header().Get("Content-Disposition") != `attachment; filename="shared-one.zip"` || string(rec.Body.Bytes()) != string([]byte{0x50, 0x4b, 0, 255})) {
			t.Fatal("original ZIP download changed")
		}
	}
	before := calls
	for _, action := range []string{"delete", "execute", "../secrets", "read?token=bad"} {
		rec := httptest.NewRecorder()
		proxy.ServeHTTP(rec, httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/skills/"+action, nil))
		if rec.Code != 404 {
			t.Errorf("unexpected route %s: %d", action, rec.Code)
		}
	}
	if calls != before {
		t.Fatal("unlisted Skill path reached upstream")
	}
}

func TestSkillLibraryPackageEnvelopeLimits(t *testing.T) {
	for _, action := range []string{"inspect", "preview", "commit", "list"} {
		for _, streamed := range []bool{false, true} {
			for _, size := range []int{256*1024 + 1, MaxRequestBytes, MaxRequestBytes + 1} {
				calls := 0
				payload := strings.Repeat("x", size)
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					body, err := io.ReadAll(r.Body)
					if err != nil || string(body) != payload {
						t.Error("Skill envelope was truncated or changed")
					}
					io.WriteString(w, `{"ok":true}`)
				}))
				proxy, err := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified", nil })
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/skills/"+action, strings.NewReader(payload))
				req.Header.Set("Origin", "https://codrive-test.example")
				if streamed {
					req.ContentLength = -1
				}
				rec := httptest.NewRecorder()
				proxy.ServeHTTP(rec, req)
				upstream.Close()
				allowed := action != "list" && size <= MaxRequestBytes
				if allowed && (rec.Code != http.StatusOK || calls != 1) || !allowed && (rec.Code != http.StatusRequestEntityTooLarge || calls != 0) {
					t.Errorf("action=%s streamed=%t size=%d status=%d upstreamCalls=%d", action, streamed, size, rec.Code, calls)
				}
			}
		}
	}
}
