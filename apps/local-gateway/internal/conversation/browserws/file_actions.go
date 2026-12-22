package browserws

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func (h *Files) fileAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		localError(w, 405, "method_not_allowed")
		return
	}
	var input struct {
		WorkspaceRef string `json:"workspace_ref"`
		Path         string `json:"path"`
		Action       string `json:"action"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&input) != nil {
		localError(w, 400, "invalid_payload")
		return
	}
	switch input.Action {
	case "open", "open-with", "reveal", "save-as", "trash":
	default:
		localError(w, 400, "invalid_action")
		return
	}
	if !filepath.IsLocal(input.Path) || filepath.Clean(input.Path) != input.Path || strings.Contains(input.Path, "\\") {
		localError(w, 403, "path_outside_workspace")
		return
	}
	binding, err := h.access.store.ResolveDocumentWorkspace(r.Context(), input.WorkspaceRef, input.Path)
	if err != nil {
		localError(w, 404, "workspace_unavailable")
		return
	}
	path, err := filepath.EvalSymlinks(filepath.Join(binding.RealPath, input.Path))
	if err != nil {
		localError(w, 404, "file_unavailable")
		return
	}
	relative, err := filepath.Rel(binding.RealPath, path)
	if err != nil || !filepath.IsLocal(relative) {
		localError(w, 403, "path_outside_workspace")
		return
	}
	if input.Action == "trash" && path != filepath.Join(binding.RealPath, input.Path) {
		localError(w, 403, "symlink_trash_unsupported")
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		localError(w, 415, "not_regular_file")
		return
	}
	// These operations are document actions, never an arbitrary executable launcher.
	switch strings.ToLower(filepath.Ext(path)) {
	case ".zip":
		// Archives may be located in Finder, never opened or extracted here.
		if input.Action != "reveal" {
			localError(w, 415, "unsupported_document_format")
			return
		}
	case ".md", ".markdown", ".txt", ".html", ".htm", ".xmind", ".pdf", ".docx", ".xlsx", ".csv", ".json", ".png", ".jpg", ".jpeg", ".gif", ".webp":
	default:
		localError(w, 415, "unsupported_document_format")
		return
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		part = strings.ToLower(part)
		if part == ".git" || part == ".ssh" || part == ".aws" || strings.HasPrefix(part, ".env") || strings.HasPrefix(part, "credentials") {
			localError(w, 403, "sensitive_file")
			return
		}
	}
	if !h.fileActionBusy.CompareAndSwap(false, true) {
		localError(w, 409, "file_action_busy")
		return
	}
	defer h.fileActionBusy.Store(false)
	cancelled, err := h.nativeFileAction(r.Context(), input.Action, path)
	if err != nil {
		code := "file_action_failed"
		if errors.Is(err, os.ErrExist) {
			code = "destination_exists"
		}
		localError(w, 503, code)
		return
	}
	localReply(w, 200, map[string]any{"cancelled": cancelled})
}

func nativeDocumentAction(ctx context.Context, action, path string) (bool, error) {
	if runtime.GOOS != "darwin" {
		return false, errors.New("native file actions require macOS")
	}
	if action == "open" {
		return false, exec.CommandContext(ctx, "/usr/bin/open", "--", path).Run()
	}
	if action == "reveal" {
		return false, exec.CommandContext(ctx, "/usr/bin/open", "-R", "--", path).Run()
	}
	// File names are argv, never script or shell interpolation.
	var script string
	switch action {
	case "open-with":
		script = `on run argv
try
 activate
 set chosenApp to choose application with prompt "选择打开文档的应用" as alias
 return POSIX path of chosenApp
on error number -128
 return ""
end try
end run`
	case "save-as":
		script = `on run argv
try
 activate
 set targetFile to choose file name with prompt "将文档另存为" default name (item 1 of argv)
 return POSIX path of targetFile
on error number -128
 return ""
end try
end run`
	case "trash":
		script = `on run argv
 try
 tell application "Finder" to delete (POSIX file (item 1 of argv))
 return "done"
 on error number -128
 return ""
 end try
end run`
	default:
		return false, errors.New("unknown document action")
	}
	arg := path
	if action == "save-as" {
		arg = filepath.Base(path)
	}
	output, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script, "--", arg).Output()
	if err != nil {
		return false, err
	}
	target := strings.TrimSuffix(string(output), "\n")
	if target == "" {
		return true, nil
	}
	if action == "open-with" {
		return false, exec.CommandContext(ctx, "/usr/bin/open", "-a", target, "--", path).Run()
	}
	if action == "trash" {
		return false, nil
	}
	return false, copyDocument(path, target)
}

func copyDocument(path, target string) error {
	// Preserve the source and any existing target, including symlinks. A chosen
	// existing name produces a clear retry message instead of silently overwriting.
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		os.Remove(target)
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
}
