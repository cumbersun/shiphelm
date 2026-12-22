package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// RunActivityCommentMigrationHandler migrates legacy PostgreSQL comments into
// MongoDB activity_comments without triggering normal comment side effects.
func RunActivityCommentMigrationHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ActivityCommentMigrationRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.MigrateActivityComments(r.Context(), svcCtx, &req)
		if err != nil {
			writeInnerActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
