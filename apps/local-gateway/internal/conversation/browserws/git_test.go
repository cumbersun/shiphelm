package browserws

import (
	"context"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHTTPReadOnlyChangesAndDiff(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git: %s %v", out, err)
		}
	}
	git("init")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "a.go")
	git("commit", "-m", "fixture")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("after\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.md"), []byte("new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "git.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	binding, err := db.BindWorkspace(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	call := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/execution/v1"+path+"workspace_ref="+binding.WorkspaceRef, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Origin", "http://localhost:5173")
		rec := httptest.NewRecorder()
		NewFiles(db, []string{"http://localhost:5173"}, dir).ServeHTTP(rec, req)
		return rec
	}
	if r := call("/git/changes?"); r.Code != 200 || !strings.Contains(r.Body.String(), "a.go") || !strings.Contains(r.Body.String(), "untracked") {
		t.Fatalf("changes %d %s", r.Code, r.Body)
	}
	if r := call("/git/diff?path=a.go&"); r.Code != 200 || !strings.Contains(r.Body.String(), "+after") {
		t.Fatalf("diff %d %s", r.Code, r.Body)
	}
	if r := call("/git/diff?path=../secret&"); r.Code != 403 {
		t.Fatalf("escape: %d", r.Code)
	}
	git("diff", "--exit-code", "--cached") // endpoint did not stage files
	git("add", "a.go")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("after\nunstaged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := call("/git/diff?path=a.go&"); r.Code != 200 || !strings.Contains(r.Body.String(), "+after") || !strings.Contains(r.Body.String(), "+unstaged") {
		t.Fatalf("combined diff %d %s", r.Code, r.Body)
	}
	git("diff", "--exit-code", "--cached", "--", "new.md") // untracked stays untracked
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "inside.md"), []byte("inside"), 0600); err != nil {
		t.Fatal(err)
	}
	binding, err = db.BindWorkspace(context.Background(), filepath.Join(dir, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	if r := call("/git/changes?"); r.Code != 200 || !strings.Contains(r.Body.String(), "inside.md") || strings.Contains(r.Body.String(), "a.go") || strings.Contains(r.Body.String(), "new.md") {
		t.Fatalf("subdir leaked %d %s", r.Code, r.Body)
	}
}
