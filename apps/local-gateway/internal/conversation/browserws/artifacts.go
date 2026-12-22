package browserws

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (h *Files) artifactDirectory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		localError(w, 405, "method_not_allowed")
		return
	}
	var input struct {
		ConversationID string `json:"conversation_id"`
		WorkspaceRef   string `json:"workspace_ref"`
		Path           string `json:"path"`
	}
	var defaultRoot string
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&input) != nil || strings.TrimSpace(input.ConversationID) == "" || len(input.ConversationID) > 200 {
		localError(w, 400, "invalid_conversation")
		return
	}
	if input.Path == "" {
		ref, err := h.access.store.ArtifactDirectory(r.Context(), input.ConversationID)
		if err != nil {
			localError(w, 500, "directory_config_failed")
			return
		}
		if ref != "" {
			binding, err := h.access.store.ResolveWorkspace(r.Context(), ref)
			if err != nil {
				localError(w, 404, "artifact_directory_unavailable")
				return
			}
			info, err := os.Stat(binding.RealPath)
			if err != nil || !info.IsDir() {
				localError(w, 404, "artifact_directory_unavailable")
				return
			}
			localReply(w, 200, workspaceData(binding))
			return
		}
		binding, err := h.access.store.ResolveWorkspace(r.Context(), input.WorkspaceRef)
		if err != nil {
			localError(w, 404, "workspace_unavailable")
			return
		}
		root, err := os.OpenRoot(binding.RealPath)
		if err != nil {
			localError(w, 404, "workspace_unavailable")
			return
		}
		defer root.Close()
		// The only implicit write is this one child directory. Never mkdir an
		// arbitrary path supplied by the browser or follow an escaping symlink.
		if err = root.Mkdir("docs", 0700); err != nil && !errors.Is(err, os.ErrExist) {
			localError(w, 403, "directory_create_failed")
			return
		}
		info, err := root.Stat("docs")
		if err != nil || !info.IsDir() {
			localError(w, 403, "artifact_directory_unavailable")
			return
		}
		input.Path = filepath.Join(binding.RealPath, "docs")
		defaultRoot = binding.RealPath
	}
	if !filepath.IsAbs(input.Path) {
		localError(w, 400, "invalid_path")
		return
	}
	binding, err := h.access.store.BindWorkspace(r.Context(), input.Path)
	if err != nil {
		localError(w, 400, "artifact_directory_unavailable")
		return
	}
	// BindWorkspace canonicalizes again. Do not persist a default that was
	// replaced by an escaping symlink between the rooted check and binding.
	if defaultRoot != "" {
		rel, err := filepath.Rel(defaultRoot, binding.RealPath)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			localError(w, 403, "artifact_directory_unavailable")
			return
		}
	}
	if err = h.access.store.SetArtifactDirectory(r.Context(), input.ConversationID, binding.WorkspaceRef); err != nil {
		localError(w, 500, "directory_config_failed")
		return
	}
	localReply(w, 200, workspaceData(binding))
}
