package browserws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocumentOverwrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "plan.md")
	os.WriteFile(path, []byte("before"), 0600)
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewFiles(db, []string{"http://localhost:5173"}, root)
	call := func(route string, body any, origin string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "/api/execution/v1"+route, strings.NewReader(string(raw)))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	bound := call("/workspaces/bind", map[string]string{"path": root}, "http://localhost:5173")
	var b struct {
		Data struct {
			Ref string `json:"workspace_ref"`
		}
	}
	json.Unmarshal(bound.Body.Bytes(), &b)
	hash := sha256.Sum256([]byte("before"))
	body := map[string]string{"workspace_ref": b.Data.Ref, "path": "plan.md", "content": "after", "expected_sha256": hex.EncodeToString(hash[:])}
	for _, tc := range []struct {
		path, origin string
		code         int
	}{{"../outside.md", "http://localhost:5173", 403}, {"plan.md", "https://evil.example", 403}, {"missing.md", "http://localhost:5173", 404}} {
		body["path"] = tc.path
		if w := call("/files/write", body, tc.origin); w.Code != tc.code {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body)
		}
	}
	body["path"] = "plan.md"
	if w := call("/files/write", body, "http://localhost:5173"); w.Code != 200 {
		t.Fatalf("write: %d %s", w.Code, w.Body)
	}
	content, _ := os.ReadFile(path)
	if string(content) != "after" {
		t.Fatal(string(content))
	}
	files, _ := os.ReadDir(root)
	if len(files) != 1 {
		t.Fatal("created extra version")
	}
	if w := call("/files/write", body, "http://localhost:5173"); w.Code != 409 {
		t.Fatalf("stale: %d", w.Code)
	}
	content, _ = os.ReadFile(path)
	if string(content) != "after" {
		t.Fatal("stale write changed content")
	}
	outside := filepath.Join(t.TempDir(), "secret.md")
	os.WriteFile(outside, []byte("before"), 0600)
	os.Symlink(outside, filepath.Join(root, "link.md"))
	body["path"] = "link.md"
	if w := call("/files/write", body, "http://localhost:5173"); w.Code != 403 {
		t.Fatalf("symlink: %d", w.Code)
	}
	for _, tc := range []struct {
		name, original, content string
		code                    int
	}{
		{"script.sh", "before", "after", 415},
		{"credentials.md", "before", "after", 403},
		{"binary.txt", "a\x00b", "after", 415},
		{"large.md", "before", strings.Repeat("x", (2<<20)+1), 413},
	} {
		os.WriteFile(filepath.Join(root, tc.name), []byte(tc.original), 0600)
		body["path"], body["content"] = tc.name, tc.content
		if w := call("/files/write", body, "http://localhost:5173"); w.Code != tc.code {
			t.Fatalf("%s: %d", tc.name, w.Code)
		}
		got, _ := os.ReadFile(filepath.Join(root, tc.name))
		if string(got) != tc.original {
			t.Fatal("rejected write modified file")
		}
	}

}
