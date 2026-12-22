package browserws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"unicode/utf8"

	"gateai_aicp/apps/local-gateway/internal/conversation/attachments"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

// Files serves only the new browser contract; legacy filesystem routes are untouched.
type Files struct {
	pickFile            func(context.Context) (string, error)
	pickingFile         atomic.Bool
	nativeFileAction    func(context.Context, string, string) (bool, error)
	fileActionBusy      atomic.Bool
	Approvals           ApprovalController
	GenerateTitle       func(context.Context, string) (string, error)
	generatingTitle     atomic.Bool
	access              *Handler
	workingDir          string
	Images              *attachments.Store
	pickDirectory       func(context.Context) (string, error)
	pickingDirectory    atomic.Bool
	CLIStatus           func(context.Context, string) (protocol.ProviderCapability, error)
	RefreshCapabilities func(context.Context, string) ([]protocol.ProviderCapability, error)
}

func NewFiles(db *store.Store, origins []string, workingDir string) *Files {
	return &Files{access: New(db, origins), workingDir: workingDir, pickDirectory: nativeDirectoryPicker, pickFile: nativeFilePicker, nativeFileAction: nativeDocumentAction}
}
func localReply(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	message := "success"
	if status >= 400 {
		message = http.StatusText(status)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": status, "message": message, "data": data})
}
func localError(w http.ResponseWriter, status int, code string) {
	localReply(w, status, map[string]string{"error_code": code})
}
func (h *Files) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() || !h.access.origins[r.Header.Get("Origin")] {
		localError(w, 403, "forbidden_origin")
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Gateway-ID")
		w.WriteHeader(204)
		return
	}
	route := strings.TrimPrefix(r.URL.Path, "/api/execution/v1")
	if route == "/identity" {
		if r.Method != http.MethodGet {
			localError(w, 405, "method_not_allowed")
			return
		}
		if h.Images == nil || h.Images.GatewayID() == "" {
			localError(w, 503, "gateway_identity_unavailable")
			return
		}
		localReply(w, 200, map[string]string{"gateway_id": h.Images.GatewayID()})
		return
	}
	if route == "/files/pick" {
		h.chooseFile(w, r)
		return
	}
	if route == "/files/write" {
		h.writeDocument(w, r)
		return
	}
	if route == "/files/action" {
		h.fileAction(w, r)
		return
	}
	if route == "/approvals" {
		h.approvals(w, r)
		return
	}
	if route == "/conversation-title" {
		h.conversationTitle(w, r)
		return
	}
	if name, ok := strings.CutPrefix(route, "/cli-status/"); ok {
		if r.Method != http.MethodGet {
			localError(w, 405, "method_not_allowed")
			return
		}
		if name != "codex" && name != "cursor" && name != "claude" {
			localError(w, 400, "invalid_provider")
			return
		}
		if h.CLIStatus == nil {
			localError(w, 503, "cli_status_unavailable")
			return
		}
		result, err := h.CLIStatus(r.Context(), name)
		if err != nil {
			localError(w, 503, "cli_status_failed")
			return
		}
		localReply(w, 200, map[string]any{"provider": result.Provider, "installed": result.Installed, "authentication": result.Authentication})
		return
	}
	scopedRefresh := strings.HasPrefix(route, "/capabilities/") && strings.HasSuffix(route, "/refresh")
	if route == "/capabilities/refresh" || scopedRefresh {
		target := ""
		if route != "/capabilities/refresh" {
			target = strings.TrimSuffix(strings.TrimPrefix(route, "/capabilities/"), "/refresh")
			if target != "codex" && target != "cursor" && target != "claude" {
				localError(w, 400, "invalid_provider")
				return
			}
		}
		if r.Method != http.MethodPost {
			localError(w, 405, "method_not_allowed")
			return
		}
		if h.RefreshCapabilities == nil {
			localError(w, 503, "capability_refresh_unavailable")
			return
		}
		providers, err := h.RefreshCapabilities(r.Context(), target)
		if err != nil {
			localError(w, 503, "capability_refresh_failed")
			return
		}
		localReply(w, 200, map[string]any{"provider_capabilities": providers})
		return
	}
	if route == "/workspaces/pick-directory" {
		h.chooseDirectory(w, r)
		return
	}
	if route == "/workspaces/resolve-bound-file" {
		if r.Method != http.MethodPost {
			localError(w, 405, "method_not_allowed")
			return
		}
		var input struct {
			Path string `json:"path"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&input) != nil {
			localError(w, 400, "invalid_path")
			return
		}
		binding, path, err := h.access.store.ResolveBoundFile(r.Context(), input.Path)
		if err != nil {
			localError(w, 403, "path_outside_authorized_directories")
			return
		}
		localReply(w, 200, map[string]any{"directory": workspaceData(binding), "path": path})
		return
	}
	if route == "/attachments/images" || route == "/attachments/images/content" {
		h.imageAttachment(w, r, route)
		return
	}
	if route == "/git/changes" || route == "/git/diff" || route == "/git/info" {
		h.gitRead(w, r, route)
		return
	}
	if route == "/artifacts/directory" {
		h.artifactDirectory(w, r)
		return
	}
	if route == "/workspaces/bind" {
		if r.Method != http.MethodPost {
			localError(w, 405, "method_not_allowed")
			return
		}
		var input struct {
			Path string `json:"path"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		if dec.Decode(&input) != nil || !filepath.IsAbs(input.Path) {
			localError(w, 400, "invalid_path")
			return
		}
		binding, err := h.access.store.BindWorkspace(r.Context(), input.Path)
		if err != nil {
			localError(w, 400, "workspace_unavailable")
			return
		}
		localReply(w, 200, workspaceData(binding))
		return
	}
	if r.Method != http.MethodGet {
		localError(w, 405, "method_not_allowed")
		return
	}
	if route == "/workspaces/resolve" {
		binding, err := h.access.store.ResolveRunWorkspace(r.Context(), r.URL.Query().Get("run_id"), r.URL.Query().Get("conversation_id"), r.URL.Query().Get("workspace_ref"), h.workingDir)
		if err != nil {
			localError(w, 404, "workspace_unavailable")
			return
		}
		localReply(w, 200, workspaceData(binding))
		return
	}
	if route != "/files" && route != "/files/search" && route != "/files/content" && route != "/files/download" && route != "/files/stat" {
		localError(w, 404, "not_found")
		return
	}
	ref := r.URL.Query().Get("workspace_ref")
	binding, err := h.access.store.ResolveDocumentWorkspace(r.Context(), ref, r.URL.Query().Get("path"))
	if err != nil {
		if strings.HasPrefix(ref, "file_") {
			localError(w, 403, "path_outside_workspace")
		} else {
			localError(w, 404, "workspace_unavailable")
		}
		return
	}
	path := r.URL.Query().Get("path")
	if path != "" && (!filepath.IsLocal(path) || filepath.Clean(path) != path || strings.Contains(path, "\\")) {
		localError(w, 403, "path_outside_workspace")
		return
	}
	if path == "" {
		path = "."
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(binding.RealPath, path))
	if err != nil {
		localError(w, 404, "file_unavailable")
		return
	}
	rel, err := filepath.Rel(binding.RealPath, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		localError(w, 403, "path_outside_workspace")
		return
	}
	// Root provides traversal-resistant opening even if a symlink changes after validation.
	root, err := os.OpenRoot(binding.RealPath)
	if err != nil {
		localError(w, 404, "workspace_unavailable")
		return
	}
	defer root.Close()
	if route == "/files/search" {
		entries, partial := searchWorkspaceFiles(r.Context(), root, r.URL.Query().Get("q"))
		localReply(w, 200, map[string]any{"entries": entries, "truncated": partial})
		return
	}
	file, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		localError(w, 403, "file_unavailable")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		localError(w, 404, "file_unavailable")
		return
	}
	if route == "/files/stat" {
		if !info.Mode().IsRegular() {
			localError(w, 415, "not_regular_file")
			return
		}
		localReply(w, 200, map[string]any{"workspace_ref": ref, "path": r.URL.Query().Get("path"), "type": "file", "size": info.Size(), "modified_at": info.ModTime().UTC()})
		return
	}
	if route == "/files/content" || route == "/files/download" {
		if !info.Mode().IsRegular() {
			localError(w, 415, "not_regular_file")
			return
		}
		maxSize := int64(2 << 20)
		if route == "/files/download" {
			for _, part := range strings.Split(filepath.ToSlash(resolved), "/") {
				part = strings.ToLower(part)
				if part == ".env" || strings.HasPrefix(part, ".env.") || part == ".ssh" || part == ".aws" || part == ".git" || part == "credentials" || strings.HasPrefix(part, "credentials.") {
					localError(w, 403, "sensitive_file")
					return
				}
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".zip", ".md", ".markdown", ".html", ".htm", ".xmind", ".txt", ".json", ".csv", ".pdf", ".docx", ".xlsx", ".png", ".jpg", ".jpeg", ".gif", ".webp":
			default:
				localError(w, 415, "unsupported_document_format")
				return
			}
			maxSize = 100 << 20
		}
		if info.Size() > maxSize {
			localError(w, 413, "file_too_large")
			return
		}
		content, err := io.ReadAll(io.LimitReader(file, maxSize+1))
		if err != nil {
			localError(w, 500, "read_failed")
			return
		}
		if int64(len(content)) > maxSize {
			localError(w, 413, "file_too_large")
			return
		}
		if route == "/files/download" {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
			w.WriteHeader(200)
			_, _ = w.Write(content)
			return
		}
		if !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
			localError(w, 415, "not_utf8_text")
			return
		}
		digest := sha256.Sum256(content)
		localReply(w, 200, map[string]any{"workspace_ref": ref, "path": r.URL.Query().Get("path"), "content": string(content), "size": len(content), "modified_at": info.ModTime().UTC(), "sha256": hex.EncodeToString(digest[:])})
		return
	}
	if !info.IsDir() {
		localError(w, 400, "not_directory")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	entries := make([]map[string]any, 0)
	truncated := false
	for {
		batch, readErr := file.ReadDir(64)
		for _, entry := range batch {
			if entry.Name() == ".git" || entry.Name() == "node_modules" {
				continue
			}
			entryPath := filepath.Join(path, entry.Name())
			stat, err := root.Stat(entryPath)
			if err != nil || (!stat.IsDir() && !stat.Mode().IsRegular()) {
				continue
			}
			if len(entries) == limit {
				truncated = true
				break
			}
			kind := "file"
			if stat.IsDir() {
				kind = "directory"
			}
			entries = append(entries, map[string]any{"name": entry.Name(), "path": entryPath, "type": kind, "size": stat.Size(), "modified_at": stat.ModTime().UTC()})
		}
		if truncated || readErr == io.EOF {
			break
		}
		if readErr != nil {
			localError(w, 500, "read_failed")
			return
		}
	}
	localReply(w, 200, map[string]any{"workspace_ref": ref, "path": r.URL.Query().Get("path"), "entries": entries, "truncated": truncated})
}
func workspaceData(binding store.WorkspaceBinding) map[string]string {
	return map[string]string{"workspace_ref": binding.WorkspaceRef, "display_name": binding.DisplayName, "path": binding.RealPath}
}
