package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

func ListVibeToolsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewVibeToolsLogic(r.Context(), svcCtx).List()
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetVibeToolsLandscapeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewVibeToolsLogic(r.Context(), svcCtx).Landscape()
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
