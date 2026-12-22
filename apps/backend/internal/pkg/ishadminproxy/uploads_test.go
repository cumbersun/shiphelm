package ishadminproxy

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTrialUploadsPreserveMultipartAndVerifiedContext(t *testing.T) {
	var payload bytes.Buffer
	form := multipart.NewWriter(&payload)
	part, _ := form.CreateFormFile("files", "original.txt")
	part.Write(bytes.Repeat([]byte("a"), 300*1024))
	form.Close()
	const query = "threadId=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa&expert=codrive_abee&spaceId="
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if !bytes.Equal(body, payload.Bytes()) || r.URL.RawQuery != query || r.Header.Get("Content-Type") != form.FormDataContentType() || r.Header.Get("Auth-Token") != "verified" || r.Header.Get("Auth-Username") != "alice" || r.Header.Get("X-CSRF-Token") != "csrf" {
			t.Error("upload bytes, boundary, scope or authentication changed")
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer upstream.Close()
	proxy, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified", nil })
	req := httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/trial/uploads?"+query, bytes.NewReader(payload.Bytes()))
	req.Header.Set("Origin", "https://codrive-test.example")
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("X-CSRF-Token", "csrf")
	req.Header.Set("Auth-Username", "forged")
	rec := httptest.NewRecorder()
	proxy.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || calls != 1 {
		t.Fatalf("multipart upload not forwarded: status=%d calls=%d", rec.Code, calls)
	}
	for _, path := range []string{"trial/uploads/config", "trial/uploads/preview", "trial/uploads/download"} {
		if Routes()[Prefix+"/api/"+path] != "POST" {
			t.Fatalf("missing attachment route: %s", path)
		}
	}
	for _, suffix := range []string{"", "?expert=e", "?" + query + "&expert=another", "?" + query + "&token=forged", "?" + query + "&extra=%zz", "?" + query + strings.Repeat("a", 600)} {
		req = httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/trial/uploads"+suffix, nil)
		req.Header.Set("Origin", "https://codrive-test.example")
		rec = httptest.NewRecorder()
		proxy.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("invalid query forwarded: %d", rec.Code)
		}
	}
	for _, path := range []string{"trial/uploads/config?" + query, "trial/uploads/extra?" + query, "trial/history?" + query} {
		req = httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/"+path, nil)
		req.Header.Set("Origin", "https://codrive-test.example")
		rec = httptest.NewRecorder()
		proxy.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("query leaked to another route: %d", rec.Code)
		}
	}
	if calls != 1 {
		t.Fatalf("rejected query reached upstream: %d", calls)
	}
}

func TestTrialUploadBodyLimitBeforeForwarding(t *testing.T) {
	const limit = 10*1024*1024 + 65536
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; io.Copy(io.Discard, r.Body) }))
	defer upstream.Close()
	proxy, _ := New(upstream.URL, "https://codrive-test.example", func(*http.Request) (string, string, error) { return "alice", "verified", nil })
	for _, extra := range []int{0, 1} {
		for _, chunked := range []bool{false, true} {
			req := httptest.NewRequest("POST", "https://codrive-test.example"+Prefix+"/api/trial/uploads?threadId=t&expert=e&spaceId=", strings.NewReader(strings.Repeat("a", limit+extra)))
			req.Header.Set("Origin", "https://codrive-test.example")
			if chunked {
				req.ContentLength = -1
				req.TransferEncoding = []string{"chunked"}
			}
			rec := httptest.NewRecorder()
			proxy.ServeHTTP(rec, req)
			want := http.StatusOK
			if extra > 0 {
				want = http.StatusRequestEntityTooLarge
			}
			if rec.Code != want {
				t.Fatalf("extra=%d chunked=%t status=%d want=%d", extra, chunked, rec.Code, want)
			}
		}
	}
	if calls != 2 {
		t.Fatalf("oversized upload reached upstream: %d", calls)
	}
}
