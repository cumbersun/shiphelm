package browserws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/google/uuid"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func (h *Files) chooseFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		localError(w, 405, "method_not_allowed")
		return
	}
	if _, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 1024)); err != nil {
		localError(w, 400, "invalid_payload")
		return
	}
	if !h.pickingFile.CompareAndSwap(false, true) {
		localError(w, 409, "file_picker_busy")
		return
	}
	defer h.pickingFile.Store(false)
	path, err := h.pickFile(r.Context())
	if err != nil {
		localError(w, 503, "file_picker_unavailable")
		return
	}
	if path == "" {
		localReply(w, 200, map[string]any{"cancelled": true})
		return
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		localError(w, 404, "file_unavailable")
		return
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		part = strings.ToLower(part)
		if part == ".git" || part == ".ssh" || part == ".aws" || strings.HasPrefix(part, ".env") || strings.HasPrefix(part, "credentials") {
			localError(w, 403, "sensitive_file")
			return
		}
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".html", ".htm", ".xmind", ".txt", ".json", ".csv", ".pdf", ".docx", ".xlsx", ".png", ".jpg", ".jpeg", ".gif", ".webp":
	default:
		localError(w, 415, "unsupported_document_format")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		localError(w, 404, "file_unavailable")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		localError(w, 415, "not_regular_file")
		return
	}
	if info.Size() > 100<<20 {
		localError(w, 413, "file_too_large")
		return
	}
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(f, (100<<20)+1))
	if err != nil || size > 100<<20 {
		localError(w, 413, "file_too_large")
		return
	}
	ref, err := h.access.store.BindSelectedFile(r.Context(), path)
	if err != nil {
		localError(w, 500, "file_binding_failed")
		return
	}
	localReply(w, 200, map[string]any{"cancelled": false, "file": map[string]any{"id": uuid.NewString(), "name": filepath.Base(path), "size": size, "sha256": hex.EncodeToString(hash.Sum(nil)), "path": path, "workspaceRef": ref}})
}
func nativeFilePicker(ctx context.Context) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("native file picker requires macOS")
	}
	const script = `try
 activate
 set selectedFile to choose file with prompt "选择要关联到 Workflow 的本地文档（编辑将保存到原文件）"
 return POSIX path of selectedFile
on error number -128
 return ""
end try`
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script).Output()
	return strings.TrimSuffix(string(out), "\n"), err
}
