package browserws

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeFileActionsBoundaries(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "plan.md"), []byte("plan"), 0600)
	os.WriteFile(filepath.Join(root, "report.ZIP"), []byte("zip"), 0600)
	os.WriteFile(filepath.Join(root, ".env.zip"), []byte("secret"), 0600)
	os.Symlink(filepath.Join(root, "plan.md"), filepath.Join(root, "alias.md"))
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0600)
	os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "escape.md"))
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	binding, err := db.BindWorkspace(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	h := NewFiles(db, []string{"http://localhost:5173"}, root)
	calls := 0
	h.nativeFileAction = func(_ context.Context, action, path string) (bool, error) {
		calls++
		if path != filepath.Join(binding.RealPath, "plan.md") && path != filepath.Join(binding.RealPath, "report.ZIP") {
			t.Fatalf("unexpected path %s", path)
		}
		return action == "save-as", nil
	}
	for _, tc := range []struct {
		action, path, method, origin string
		status                       int
	}{
		{"open", "plan.md", "POST", "http://localhost:5173", 200}, {"reveal", "plan.md", "POST", "http://localhost:5173", 200}, {"open-with", "plan.md", "POST", "http://localhost:5173", 200}, {"save-as", "plan.md", "POST", "http://localhost:5173", 200},
		{"trash", "plan.md", "POST", "http://localhost:5173", 200},
		{"reveal", "report.ZIP", "POST", "http://localhost:5173", 200},
		{"open", "report.ZIP", "POST", "http://localhost:5173", 415},
		{"open-with", "report.ZIP", "POST", "http://localhost:5173", 415},
		{"trash", "report.ZIP", "POST", "http://localhost:5173", 415},
		{"reveal", ".env.zip", "POST", "http://localhost:5173", 403},
		{"reveal", "../report.ZIP", "POST", "http://localhost:5173", 403},
		{"reveal", "escape.md", "POST", "http://localhost:5173", 403},
		{"reveal", "report.ZIP", "POST", "https://evil.example", 403},
		{"trash", "alias.md", "POST", "http://localhost:5173", 403},
		{"open", "../secret.md", "POST", "http://localhost:5173", 403}, {"open", "escape.md", "POST", "http://localhost:5173", 403}, {"delete", "plan.md", "POST", "http://localhost:5173", 400}, {"open", "plan.md", "GET", "http://localhost:5173", 405}, {"open", "plan.md", "POST", "https://evil.example", 403},
	} {
		body, _ := json.Marshal(map[string]string{"workspace_ref": binding.WorkspaceRef, "path": tc.path, "action": tc.action})
		r := httptest.NewRequest(tc.method, "/api/execution/v1/files/action", strings.NewReader(string(body)))
		r.RemoteAddr = "127.0.0.1:123"
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body)
		}
		if tc.action == "save-as" && !strings.Contains(w.Body.String(), `"cancelled":true`) {
			t.Fatal(w.Body.String())
		}
	}
	if calls != 6 {
		t.Fatalf("unexpected native calls %d", calls)
	}
}

func TestSaveDocumentCopyPreservesExistingFiles(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "source.md"), filepath.Join(root, "copy.md")
	if err := os.WriteFile(source, []byte("current document"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyDocument(source, target); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "current document" {
		t.Fatalf("copy: %q %v", data, err)
	}
	if err := os.WriteFile(source, []byte("new content"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyDocument(source, target); !errors.Is(err, os.ErrExist) {
		t.Fatal("existing copy must be preserved", err)
	}
	if err := copyDocument(source, source); !errors.Is(err, os.ErrExist) {
		t.Fatal("source must be preserved", err)
	}
	if err := os.Symlink(target, filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	if err := copyDocument(source, filepath.Join(root, "link.md")); !errors.Is(err, os.ErrExist) {
		t.Fatal("symlink target must be preserved", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "current document" {
		t.Fatal("target overwritten")
	}
	if data, _ := os.ReadFile(source); string(data) != "new content" {
		t.Fatal("source overwritten")
	}
}
