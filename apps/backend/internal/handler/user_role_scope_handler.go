package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func ListUserRoleScopesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		userID := strings.TrimSpace(q.Get("userId"))
		if userID != "" {
			if _, err := uuid.Parse(userID); err != nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "invalid userId")
				return
			}
		}
		page := parsePositiveInt(q.Get("page"), 1, 0)
		pageSize := parsePositiveInt(q.Get("pageSize"), 20, 100)
		resp, err := logic.NewUserRoleScopeLogic(lifecycleAPIContext(r), svcCtx).List(&types.UserRoleScopesQuery{
			UserID:   userID,
			Keyword:  strings.TrimSpace(q.Get("keyword")),
			SpaceID:  strings.TrimSpace(q.Get("spaceId")),
			Page:     page,
			PageSize: pageSize,
		})
		if err != nil {
			if logic.IsRoleManagementScopeError(err) {
				writeLifecycleCause(r, w, http.StatusForbidden, err)
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func BatchPutUserRoleScopesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.BatchPutUserRoleScopesRequest
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		resp, err := logic.NewUserRoleScopeLogic(lifecycleAPIContext(r), svcCtx).BatchPut(&req)
		if err != nil {
			if err == logic.ErrCannotRemoveSelfSystemAdmin {
				writeLifecycleCause(r, w, http.StatusConflict, err)
				return
			}
			if logic.IsRoleManagementScopeError(err) {
				writeLifecycleCause(r, w, http.StatusForbidden, err)
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
