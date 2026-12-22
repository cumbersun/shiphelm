package handler

import (
	"errors"
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type iterationPath struct {
	ID string `path:"id"`
}

// ListIterationsHandler GET /api/iterations?year=&iterationType=
func ListIterationsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		year := r.URL.Query().Get("year")
		iterationType := r.URL.Query().Get("iterationType")
		l := logic.NewIterationLogic(r.Context(), svcCtx)
		resp, err := l.List(year, iterationType)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// CreateIterationHandler POST /api/iterations
func CreateIterationHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateIterationRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewIterationLogic(r.Context(), svcCtx)
		resp, err := l.Create(&req)
		if err != nil {
			switch {
			case errors.Is(err, logic.ErrIterationForbidden):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case errors.Is(err, logic.ErrIterationDuplicate):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// PatchIterationHandler PATCH /api/iterations/:id
func PatchIterationHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path iterationPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.PatchIterationRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewIterationLogic(r.Context(), svcCtx)
		resp, err := l.Patch(path.ID, &req)
		if err != nil {
			switch {
			case errors.Is(err, logic.ErrIterationForbidden):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case errors.Is(err, logic.ErrIterationNotFound):
				writeLifecycleError(r, w, http.StatusNotFound, "迭代不存在")
			case errors.Is(err, logic.ErrIterationDuplicate):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// DeleteIterationHandler DELETE /api/iterations/:id
func DeleteIterationHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path iterationPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		l := logic.NewIterationLogic(r.Context(), svcCtx)
		if err := l.Delete(path.ID); err != nil {
			switch {
			case errors.Is(err, logic.ErrIterationForbidden):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case errors.Is(err, logic.ErrIterationNotFound):
				writeLifecycleError(r, w, http.StatusNotFound, "迭代不存在")
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"id": path.ID})
	}
}
