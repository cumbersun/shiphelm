package browserws

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

func TestWorkspaceHTTPReadOnly(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("你好"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"binary": {0, 1}, "invalid-utf8": {255}, "large": make([]byte, (2<<20)+1)} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "files.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewFiles(db, []string{"http://localhost:5173"}, root)
	call := func(method, path, body, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://localhost/api/execution/v1"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	body, _ := json.Marshal(map[string]string{"path": root})
	bound := call("POST", "/workspaces/bind", string(body), "http://localhost:5173")
	if bound.Code != 200 {
		t.Fatalf("bind: %d %s", bound.Code, bound.Body)
	}
	var result struct {
		Data struct {
			Ref string `json:"workspace_ref"`
		}
	}
	json.Unmarshal(bound.Body.Bytes(), &result)
	if result.Data.Ref == "" {
		t.Fatal("missing ref")
	}
	search := call("GET", "/files/search?workspace_ref="+result.Data.Ref+"&q=HELLO", "", "http://localhost:5173")
	var matches struct {
		Data struct{ Entries []fileSearchEntry }
	}
	if err := json.Unmarshal(search.Body.Bytes(), &matches); err != nil || len(matches.Data.Entries) != 1 || matches.Data.Entries[0].Path != "hello.txt" {
		t.Fatalf("search response: %s err=%v", search.Body, err)
	}
	for _, tc := range []struct {
		method, path, origin string
		status               int
	}{
		{"GET", "/files?workspace_ref=" + result.Data.Ref, "http://localhost:5173", 200},
		{"GET", "/files/search?workspace_ref=" + result.Data.Ref + "&q=hello", "http://localhost:5173", 200},
		{"GET", "/files/search?workspace_ref=invalid&q=hello", "http://localhost:5173", 404},
		{"GET", "/files/search?workspace_ref=" + result.Data.Ref + "&q=hello", "https://evil.example", 403},
		{"GET", "/files/content?workspace_ref=" + result.Data.Ref + "&path=hello.txt", "http://localhost:5173", 200},
		{"GET", "/files/content?workspace_ref=" + result.Data.Ref + "&path=../secret", "http://localhost:5173", 403},
		{"GET", "/files?workspace_ref=" + result.Data.Ref + "&path=escape", "http://localhost:5173", 403},
		{"GET", "/files?workspace_ref=" + result.Data.Ref, "", 403},
		{"DELETE", "/files?workspace_ref=" + result.Data.Ref, "http://localhost:5173", 405},
		{"OPTIONS", "/workspaces/bind", "http://localhost:5173", 204},
		{"GET", "/files?workspace_ref=" + result.Data.Ref, "https://evil.example", 403},
		{"GET", "/files/content?workspace_ref=" + result.Data.Ref + "&path=binary", "http://localhost:5173", 415},
		{"GET", "/files/content?workspace_ref=" + result.Data.Ref + "&path=invalid-utf8", "http://localhost:5173", 415},
		{"GET", "/files/content?workspace_ref=" + result.Data.Ref + "&path=large", "http://localhost:5173", 413},
		{"GET", "/workspaces/resolve?conversation_id=new", "http://localhost:5173", 200},
	} {
		res := call(tc.method, tc.path, "", tc.origin)
		if res.Code != tc.status {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, res.Code, res.Body)
		}
		if tc.status != 403 && res.Header().Get("Access-Control-Allow-Origin") != tc.origin {
			t.Errorf("missing exact CORS origin")
		}
	}
}
