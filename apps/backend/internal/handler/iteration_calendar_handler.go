package handler

import (
	"errors"
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type iterationCalendarPath struct {
	IterationID string `path:"iterationId"`
}

// PreviewIterationCalendarsHandler POST /api/iteration-calendars/preview
func PreviewIterationCalendarsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.IterationCalendarPreviewRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewIterationCalendarLogic(r.Context(), svcCtx)
		resp, err := l.Preview(&req)
		if err != nil {
			if errors.Is(err, logic.ErrIterationConflict) {
				writeLifecycleCause(r, w, http.StatusConflict, err)
				return
			}
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// BatchCreateIterationCalendarsHandler POST /api/iteration-calendars/batch
func BatchCreateIterationCalendarsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.IterationCalendarBatchRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewIterationCalendarLogic(r.Context(), svcCtx)
		resp, err := l.BatchCreate(&req)
		if err != nil {
			switch {
			case errors.Is(err, logic.ErrIterationForbidden):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case errors.Is(err, logic.ErrIterationConflict):
				writeLifecycleCause(r, w, http.StatusConflict, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// ListIterationCalendarsHandler GET /api/iteration-calendars?from=&to=
func ListIterationCalendarsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		from := r.URL.Query().Get("from")
		to := r.URL.Query().Get("to")
		l := logic.NewIterationCalendarLogic(r.Context(), svcCtx)
		resp, err := l.List(from, to)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// PatchIterationCalendarHandler PATCH /api/iteration-calendars/:iterationId
func PatchIterationCalendarHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path iterationCalendarPath
		if err := httpx.ParsePath(r, &path); err != nil || path.IterationID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "iterationId is required")
			return
		}
		var req types.IterationCalendarPatchRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		l := logic.NewIterationCalendarLogic(r.Context(), svcCtx)
		resp, err := l.Patch(path.IterationID, &req)
		if err != nil {
			switch {
			case errors.Is(err, logic.ErrIterationNotFound):
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case errors.Is(err, logic.ErrIterationForbidden):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
