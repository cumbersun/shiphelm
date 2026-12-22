package browserws

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type gitOutput struct{ bytes.Buffer }

func (b *gitOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 2<<20 {
		return 0, errors.New("git_output_limit")
	}
	return b.Buffer.Write(p)
}
func readGit(ctx context.Context, root string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	base := []string{"--no-pager", "--no-optional-locks", "--literal-pathspecs", "-C", root, "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false"}
	cmd := exec.CommandContext(ctx, "git", append(base, args...)...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0")
	var output gitOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	err := cmd.Run()
	return output.String(), err
}

type gitFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   *int   `json:"added"`
	Removed *int   `json:"removed"`
}

func (h *Files) gitRead(w http.ResponseWriter, r *http.Request, route string) {
	if r.Method != http.MethodGet {
		localError(w, 405, "method_not_allowed")
		return
	}
	binding, err := h.access.store.ResolveWorkspace(r.Context(), r.URL.Query().Get("workspace_ref"))
	if err != nil {
		localError(w, 404, "workspace_unavailable")
		return
	}
	path := r.URL.Query().Get("path")
	if route == "/git/diff" && (path == "" || !filepath.IsLocal(path) || filepath.Clean(path) != path || strings.Contains(path, "\\")) {
		localError(w, 403, "path_outside_workspace")
		return
	}
	root, err := readGit(r.Context(), binding.RealPath, "rev-parse", "--show-toplevel")
	if err != nil {
		localError(w, 400, "not_git_repository")
		return
	}
	if route == "/git/info" {
		info, err := readGitInfo(r.Context(), binding.RealPath, strings.TrimSpace(root))
		if err != nil {
			localError(w, 422, "git_read_failed_or_too_large")
			return
		}
		localReply(w, 200, info)
		return
	}
	if _, err = readGit(r.Context(), binding.RealPath, "rev-parse", "--verify", "HEAD"); err != nil {
		localError(w, 400, "git_head_unavailable")
		return
	}
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--relative", "--no-color"}
	if route == "/git/diff" {
		patch, err := readGit(r.Context(), binding.RealPath, append(args, "HEAD", "--", path)...)
		if err != nil {
			localError(w, 422, "git_read_failed_or_too_large")
			return
		}
		localReply(w, 200, map[string]any{"path": path, "patch": patch})
		return
	}
	output, err := readGit(r.Context(), binding.RealPath, append(args, "--numstat", "-z", "HEAD", "--", ".")...)
	if err != nil {
		localError(w, 422, "git_read_failed_or_too_large")
		return
	}
	files := make([]gitFile, 0)
	for _, line := range strings.Split(output, "\x00") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		item := gitFile{Path: parts[2], Status: "tracked"}
		if a, e := strconv.Atoi(parts[0]); e == nil {
			item.Added = &a
		}
		if d, e := strconv.Atoi(parts[1]); e == nil {
			item.Removed = &d
		}
		files = append(files, item)
	}
	untracked, err := readGit(r.Context(), binding.RealPath, "ls-files", "--others", "--exclude-standard", "-z", "--", ".")
	if err != nil {
		localError(w, 422, "git_read_failed_or_too_large")
		return
	}
	for _, path := range strings.Split(untracked, "\x00") {
		if path != "" {
			files = append(files, gitFile{Path: path, Status: "untracked"})
		}
	}
	truncated := len(files) > 500
	if truncated {
		files = files[:500]
	}
	localReply(w, 200, map[string]any{"files": files, "truncated": truncated, "base": "HEAD"})
}
