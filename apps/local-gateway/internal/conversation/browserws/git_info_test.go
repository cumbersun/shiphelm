package browserws

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

func TestGitInfoHTTP(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git: %s %v", out, err)
		}
		return strings.TrimSpace(string(out))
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
	handler := NewFiles(db, []string{"http://localhost:5173"}, dir)
	call := func(ref, origin, method string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/execution/v1/git/info?workspace_ref="+ref, nil)
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	read := func() map[string]any {
		t.Helper()
		r := call(binding.WorkspaceRef, "http://localhost:5173", "GET")
		if r.Code != 200 {
			t.Fatalf("info: %d %s", r.Code, r.Body)
		}
		var body struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if r.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
		return body.Data
	}
	if r := call(binding.WorkspaceRef, "http://localhost:5173", "GET"); r.Code != 400 || !strings.Contains(r.Body.String(), "not_git_repository") {
		t.Fatalf("non-repository: %d %s", r.Code, r.Body)
	}
	git("init", "-b", "feature/footer")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	info := read()
	if info["branch"] != "feature/footer" || info["commit"] != nil || info["detached"] != false || info["repository_name"] != filepath.Base(dir) {
		t.Fatalf("unborn: %#v", info)
	}
	git("-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "展示 Git 信息")
	hash := git("rev-parse", "HEAD")
	git("remote", "add", "origin", "git@git.example.com:team/project.git")
	info = read()
	commit := info["commit"].(map[string]any)
	if info["repository_name"] != "team/project" || info["web_url"] != "https://git.example.com/team/project" || commit["hash"] != hash || commit["subject"] != "展示 Git 信息" || !strings.HasPrefix(hash, commit["short_hash"].(string)) {
		t.Fatalf("commit: %#v", info)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	binding, err = db.BindWorkspace(context.Background(), filepath.Join(dir, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	if read()["branch"] != "feature/footer" {
		t.Fatal("subdirectory did not resolve repository")
	}
	git("checkout", "--detach", "HEAD")
	info = read()
	if info["detached"] != true || info["branch"] != "" {
		t.Fatalf("detached: %#v", info)
	}
	for _, tc := range []struct{ remote, want string }{
		{"https://user:secret@git.example.com/team/project.git?token=hidden#fragment", "https://git.example.com/team/project"},
		{"ssh://git@git.example.com:2222/team/project.git", "https://git.example.com/team/project"},
		{"javascript:alert(1)", ""},
		{"/private/repository.git", ""},
		{"file:///private/repository.git", ""},
	} {
		git("remote", "set-url", "origin", tc.remote)
		info = read()
		if info["web_url"] != tc.want {
			t.Fatalf("web URL for %q: %#v", tc.remote, info)
		}
		encoded, _ := json.Marshal(info)
		if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "hidden") || strings.Contains(string(encoded), "/private/") {
			t.Fatalf("leaked remote: %s", encoded)
		}
	}
	git("remote", "remove", "origin")
	git("remote", "add", "upstream", "https://git.example.com/other/repo.git")
	if read()["repository_name"] != "other/repo" {
		t.Fatal("missing fallback remote")
	}
	git("diff", "--exit-code")
	git("diff", "--cached", "--exit-code")
	if r := call("missing", "http://localhost:5173", "GET"); r.Code != 404 {
		t.Fatalf("unknown workspace: %d", r.Code)
	}
	if r := call(binding.WorkspaceRef, "https://untrusted.invalid", "GET"); r.Code != 403 {
		t.Fatalf("origin: %d", r.Code)
	}
	if r := call(binding.WorkspaceRef, "http://localhost:5173", "POST"); r.Code != 405 {
		t.Fatalf("method: %d", r.Code)
	}
}
