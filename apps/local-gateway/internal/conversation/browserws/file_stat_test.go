package browserws

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

func TestFileStatValidatesLinkedArtifactWithoutReadingContent(t *testing.T) {
	ctx := context.Background()
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "秋天.md"), []byte("private body"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "stat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	binding, err := db.BindWorkspace(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, origin, method string
		status               int
	}{
		{"秋天.md", "http://localhost:5173", "GET", 200},
		{"missing.md", "http://localhost:5173", "GET", 404},
		{"folder", "http://localhost:5173", "GET", 415},
		{"../secret", "http://localhost:5173", "GET", 403},
		{"escape", "http://localhost:5173", "GET", 403},
		{"秋天.md", "https://evil.example", "GET", 403},
		{"秋天.md", "http://localhost:5173", "POST", 405},
	} {
		t.Run(tc.path+tc.origin+tc.method, func(t *testing.T) {
			query := url.Values{"workspace_ref": {binding.WorkspaceRef}, "path": {tc.path}}
			req := httptest.NewRequest(tc.method, "/api/execution/v1/files/stat?"+query.Encode(), nil)
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header.Set("Origin", tc.origin)
			r := httptest.NewRecorder()
			NewFiles(db, []string{"http://localhost:5173"}, dir).ServeHTTP(r, req)
			if r.Code != tc.status {
				t.Fatalf("%d %s", r.Code, r.Body)
			}
			if tc.status == 200 {
				var result struct{ Data map[string]any }
				if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if result.Data["type"] != "file" || result.Data["path"] != tc.path || result.Data["size"] != float64(12) {
					t.Fatal(result.Data)
				}
				if _, ok := result.Data["content"]; ok || strings.Contains(r.Body.String(), "private body") {
					t.Fatal("stat exposed contents")
				}
			}
		})
	}
}
