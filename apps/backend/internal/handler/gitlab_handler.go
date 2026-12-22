package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/gitlab"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// GitLabTestConnectionHandler POST /api/gitlab/test-connection
func GitLabTestConnectionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.GitLabTestConnectionRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		baseURL := strings.TrimSpace(req.BaseURL)
		token := strings.TrimSpace(req.Token)
		if baseURL == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "baseUrl is required")
			return
		}
		if token == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "token is required")
			return
		}
		if err := gitlab.NewClient(baseURL, token, 10).TestConnection(r.Context()); err != nil {
			writeLifecycleCause(r, w, http.StatusBadGateway, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"ok": true})
	}
}
