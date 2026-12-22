package browserws

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Overwrite an existing local text document, without registering another artifact.
func (h *Files) writeDocument(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		localError(w, 405, "method_not_allowed")
		return
	}
	var in struct {
		WorkspaceRef   string `json:"workspace_ref"`
		Path           string `json:"path"`
		Content        string `json:"content"`
		ExpectedSHA256 string `json:"expected_sha256"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&in) != nil {
		localError(w, 400, "invalid_payload")
		return
	}
	if len(in.Content) > 2<<20 {
		localError(w, 413, "file_too_large")
		return
	}
	if !utf8.ValidString(in.Content) || strings.ContainsRune(in.Content, 0) {
		localError(w, 415, "not_utf8_text")
		return
	}
	digest, err := hex.DecodeString(in.ExpectedSHA256)
	if err != nil || len(digest) != 32 {
		localError(w, 400, "expected_sha256_required")
		return
	}
	if !filepath.IsLocal(in.Path) || filepath.Clean(in.Path) != in.Path || strings.Contains(in.Path, "\\") {
		localError(w, 403, "path_outside_workspace")
		return
	}
	switch strings.ToLower(filepath.Ext(in.Path)) {
	case ".md", ".markdown", ".txt", ".html", ".htm", ".json", ".csv":
	default:
		localError(w, 415, "unsupported_document_format")
		return
	}
	binding, err := h.access.store.ResolveDocumentWorkspace(r.Context(), in.WorkspaceRef, in.Path)
	if err != nil {
		localError(w, 404, "workspace_unavailable")
		return
	}
	path, err := filepath.EvalSymlinks(filepath.Join(binding.RealPath, in.Path))
	if err != nil {
		localError(w, 404, "file_unavailable")
		return
	}
	rel, err := filepath.Rel(binding.RealPath, path)
	if err != nil || !filepath.IsLocal(rel) {
		localError(w, 403, "path_outside_workspace")
		return
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		part = strings.ToLower(part)
		if part == ".git" || part == ".ssh" || part == ".aws" || strings.HasPrefix(part, ".env") || strings.HasPrefix(part, "credentials") {
			localError(w, 403, "sensitive_file")
			return
		}
	}
	// Disallow symlinks for writes, including paths to sensitive files inside the root.
	if path != filepath.Join(binding.RealPath, in.Path) {
		localError(w, 403, "symlink_write_unsupported")
		return
	}
	if !h.fileActionBusy.CompareAndSwap(false, true) {
		localError(w, 409, "file_action_busy")
		return
	}
	defer h.fileActionBusy.Store(false)
	root, err := os.OpenRoot(binding.RealPath)
	if err != nil {
		localError(w, 404, "workspace_unavailable")
		return
	}
	defer root.Close()
	f, err := root.OpenFile(in.Path, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		localError(w, 403, "file_unavailable")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		localError(w, 415, "not_regular_file")
		return
	}
	if info.Size() > 2<<20 {
		localError(w, 413, "file_too_large")
		return
	}
	before, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil {
		localError(w, 500, "read_failed")
		return
	}
	if !utf8.Valid(before) || strings.ContainsRune(string(before), 0) {
		localError(w, 415, "not_utf8_text")
		return
	}
	old := sha256.Sum256(before)
	if hex.EncodeToString(old[:]) != in.ExpectedSHA256 {
		localError(w, 409, "file_changed")
		return
	}
	if _, err = f.WriteAt([]byte(in.Content), 0); err == nil {
		err = f.Truncate(int64(len(in.Content)))
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		localError(w, 500, "write_failed")
		return
	}
	next := sha256.Sum256([]byte(in.Content))
	localReply(w, 200, map[string]any{"sha256": hex.EncodeToString(next[:]), "path": in.Path, "size": len(in.Content)})
}
