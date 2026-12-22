package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func ListSkillsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).ListSkills(
			strings.TrimSpace(query.Get("status")),
			strings.TrimSpace(query.Get("category")),
			strings.TrimSpace(query.Get("visibility")),
		)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListUserSkillsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListAccessibleSkills()
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetSkillContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.SkillPathRequest
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "skill_id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).GetSkillContent(path.SkillID)
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
