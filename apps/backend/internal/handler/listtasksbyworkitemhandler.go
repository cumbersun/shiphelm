package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func ListTasksByWorkItemHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		workItemID := r.URL.Query().Get("work_item_id")
		if workItemID == "" {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "work_item_id is required")
			return
		}

		l := logic.NewListTasksByWorkItemLogic(r.Context(), svcCtx)
		tasks, err := l.ListTasksByWorkItem(workItemID)
		if err != nil {
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.OkJsonCtx(r.Context(), w, map[string]any{"tasks": tasks})
	}
}
