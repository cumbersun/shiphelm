package handler

import (
	"errors"
	"net/http"
	"strconv"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func GetFeedbackDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := logic.GetFeedbackDetail(r.Context(), svcCtx, pathvar.Vars(r)["id"])
		if err != nil {
			switch {
			case errors.Is(err, logic.ErrFeedbackAuthenticationRequired):
				writeErrorCode(r, w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
			case errors.Is(err, logic.ErrFeedbackReadDenied):
				writeErrorCode(r, w, http.StatusForbidden, "PERMISSION_DENIED", "permission denied")
			case errors.Is(err, logic.ErrFeedbackResourceRequired):
				writeErrorCode(r, w, http.StatusBadRequest, "INVALID_REQUEST", "feedback id required")
			default:
				writeError(r, w, http.StatusInternalServerError, "internal server error")
			}
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, map[string]any{"code": 200, "data": result, "message": "success"})
	}
}

func GetFeedbackHistoryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pageSize := 20
		if raw := r.URL.Query().Get("pageSize"); raw != "" {
			var err error
			pageSize, err = strconv.Atoi(raw)
			if err != nil {
				writeErrorCode(r, w, http.StatusBadRequest, "INVALID_PAGINATION", "invalid feedback history pagination")
				return
			}
		}
		result, err := logic.ListFeedbackHistory(r.Context(), svcCtx, pathvar.Vars(r)["id"], r.URL.Query().Get("cursor"), pageSize)
		if err != nil {
			switch {
			case errors.Is(err, logic.ErrFeedbackAuthenticationRequired):
				writeErrorCode(r, w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
			case errors.Is(err, logic.ErrFeedbackReadDenied):
				writeErrorCode(r, w, http.StatusForbidden, "PERMISSION_DENIED", "permission denied")
			case errors.Is(err, logic.ErrFeedbackResourceRequired), errors.Is(err, logic.ErrFeedbackHistoryPagination):
				writeErrorCode(r, w, http.StatusBadRequest, "INVALID_REQUEST", "invalid feedback history request")
			default:
				writeError(r, w, http.StatusInternalServerError, "internal server error")
			}
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, map[string]any{"code": 200, "data": result, "message": "success"})
	}
}
