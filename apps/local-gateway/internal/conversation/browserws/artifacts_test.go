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

func TestArtifactDirectoryCreatesDefaultAndRemembersExplicitExternalDirectory(t *testing.T) {
	ctx := context.Background()
	root, outside := t.TempDir(), t.TempDir()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "artifacts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	binding, err := db.BindWorkspace(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, origin string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"conversation_id": "c", "workspace_ref": binding.WorkspaceRef, "path": path})
		req := httptest.NewRequest("POST", "/api/execution/v1/artifacts/directory", strings.NewReader(string(body)))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		NewFiles(db, []string{"http://localhost:5173"}, root).ServeHTTP(rec, req)
		return rec
	}
	if r := call("", "https://evil.example"); r.Code != 403 {
		t.Fatal(r.Code)
	}
	if _, err := os.Stat(filepath.Join(root, "docs")); !os.IsNotExist(err) {
		t.Fatal("forbidden origin created docs")
	}
	if r := call("", "http://localhost:5173"); r.Code != 200 {
		t.Fatalf("default: %d %s", r.Code, r.Body)
	}
	if info, err := os.Stat(filepath.Join(root, "docs")); err != nil || !info.IsDir() {
		t.Fatal("docs not created", err)
	}
	if r := call(outside, "http://localhost:5173"); r.Code != 200 {
		t.Fatalf("external: %d %s", r.Code, r.Body)
	}
	if r := call(filepath.Join(outside, "missing"), "http://localhost:5173"); r.Code != 400 {
		t.Fatalf("missing: %d %s", r.Code, r.Body)
	}
	r := call("", "http://localhost:5173")
	var response struct {
		Data struct {
			Path string `json:"path"`
		}
	}
	if err := json.Unmarshal(r.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	realOutside, _ := filepath.EvalSymlinks(outside)
	if response.Data.Path != realOutside {
		t.Fatalf("lost directory: %s", r.Body)
	}
}

func TestArtifactDefaultDoesNotOverwriteFileOrFollowEscapingSymlink(t *testing.T) {
	for _, symlink := range []bool{false, true} {
		t.Run(map[bool]string{false: "file", true: "symlink"}[symlink], func(t *testing.T) {
			ctx := context.Background()
			dir, outside := t.TempDir(), t.TempDir()
			if symlink {
				if err := os.Symlink(outside, filepath.Join(dir, "docs")); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.WriteFile(filepath.Join(dir, "docs"), []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "default.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			binding, err := db.BindWorkspace(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(map[string]string{"conversation_id": "c", "workspace_ref": binding.WorkspaceRef})
			req := httptest.NewRequest("POST", "/api/execution/v1/artifacts/directory", strings.NewReader(string(body)))
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header.Set("Origin", "http://localhost:5173")
			rec := httptest.NewRecorder()
			NewFiles(db, []string{"http://localhost:5173"}, dir).ServeHTTP(rec, req)
			if rec.Code != 403 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if ref, _ := db.ArtifactDirectory(ctx, "c"); ref != "" {
				t.Fatal("invalid default persisted")
			}
			if !symlink {
				b, _ := os.ReadFile(filepath.Join(dir, "docs"))
				if string(b) != "keep" {
					t.Fatal("existing file overwritten")
				}
			}
		})
	}
}
