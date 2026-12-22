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

func TestPickedFileReadWriteRevealAndScope(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dir, _ = filepath.EvalSymlinks(dir)
	path := filepath.Join(dir, "plan.md")
	os.WriteFile(path, []byte("original"), 0600)
	os.WriteFile(filepath.Join(dir, "other.md"), []byte("private"), 0600)
	db, e := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	h := NewFiles(db, []string{"http://localhost:5173"}, dir)
	h.pickFile = func(context.Context) (string, error) { return path, nil }
	call := func(method, route, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/execution/v1"+route, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:123"
		r.Header.Set("Origin", "http://localhost:5173")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := call("POST", "/files/pick", "{}")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var result struct {
		Data struct {
			File struct {
				WorkspaceRef string `json:"workspaceRef"`
				Path         string `json:"path"`
			}
		}
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	ref := result.Data.File.WorkspaceRef
	if ref == "" || result.Data.File.Path != path {
		t.Fatal(w.Body)
	}
	if w = call("GET", "/files/content?workspace_ref="+ref+"&path=plan.md", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "original") {
		t.Fatal(w.Code, w.Body)
	}
	if w = call("GET", "/files/content?workspace_ref="+ref+"&path=other.md", ""); w.Code != 403 {
		t.Fatal("sibling access", w.Code, w.Body)
	}
	sum := sha256.Sum256([]byte("original"))
	body, _ := json.Marshal(map[string]string{"workspace_ref": ref, "path": "plan.md", "content": "edited", "expected_sha256": hex.EncodeToString(sum[:])})
	if w = call("POST", "/files/write", string(body)); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "edited" {
		t.Fatal(string(data))
	}
	if w = call("POST", "/files/write", string(body)); w.Code != 409 {
		t.Fatal("stale write", w.Code, w.Body)
	}
	h.nativeFileAction = func(_ context.Context, a, p string) (bool, error) {
		if a != "reveal" || p != path {
			t.Fatal(a, p)
		}
		return false, nil
	}
	body, _ = json.Marshal(map[string]string{"workspace_ref": ref, "path": "plan.md", "action": "reveal"})
	if w = call("POST", "/files/action", string(body)); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	h.pickFile = func(context.Context) (string, error) { return "", nil }
	if w = call("POST", "/files/pick", "{}"); !strings.Contains(w.Body.String(), `"cancelled":true`) {
		t.Fatal(w.Body)
	}
	os.Remove(path)
	if w = call("GET", "/files/stat?workspace_ref="+ref+"&path=plan.md", ""); w.Code != 404 {
		t.Fatal(w.Code, w.Body)
	}
}
