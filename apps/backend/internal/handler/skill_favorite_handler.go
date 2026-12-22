package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type skillFavoritePath struct {
	SkillID string `path:"skillId"`
}

func SetSkillFavoriteHandler(svcCtx *svc.ServiceContext, favorite bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillFavoritePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "skillId is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).SetSkillFavorite(
			path.SkillID,
			favorite,
			strings.TrimSpace(r.URL.Query().Get("workItemId")),
		)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, logic.ErrSkillNotFound) {
				status = http.StatusNotFound
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
