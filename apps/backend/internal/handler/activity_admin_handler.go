package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func ListAdminAuditLogsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var query types.AdminAuditLogsQuery
		if err := httpx.ParseForm(r, &query); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidQueryParameters, "invalid query parameters")
			return
		}
		resp, err := logic.NewActivityLogic(r.Context(), svcCtx).ListAdminAuditLogs(&query)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetAdminAuditLogHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.AdminAuditLogPathRequest
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.AuditID) == "" {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "id is required")
			return
		}
		resp, err := logic.NewActivityLogic(r.Context(), svcCtx).GetAdminAuditLog(path.AuditID)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateInternalActivityEventHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateInternalActivityEventRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if err := logic.CreateInternalActivityEvent(r.Context(), svcCtx, &req); err != nil {
			writeInnerActivityError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, types.InternalWriteResponse{OK: true})
	}
}

func CreateInternalAuditLogHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateInternalAuditLogRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if err := logic.CreateInternalAuditLog(r.Context(), svcCtx, &req); err != nil {
			writeInnerActivityError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, types.InternalWriteResponse{OK: true})
	}
}

func writeInnerActivityError(r *http.Request, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, logic.ErrActivityInvalidRequest):
		writeInnerContractError(r, w, http.StatusBadRequest, err.Error())
	case errors.Is(err, logic.ErrActivityForbidden), errors.Is(err, logic.ErrPermAuditLogAdmin):
		writeInnerContractError(r, w, http.StatusForbidden, err.Error())
	case errors.Is(err, logic.ErrActivityNotFound):
		writeInnerContractError(r, w, http.StatusNotFound, err.Error())
	case errors.Is(err, logic.ErrActivityStoreNotConfigured):
		writeInnerContractError(r, w, http.StatusServiceUnavailable, err.Error())
	default:
		writeInnerContractError(r, w, http.StatusInternalServerError, err.Error())
	}
}

func ReconcileActivityCollabHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityItemPathRequest
		var body types.ActivityCollabReconcileRequest
		if httpx.ParsePath(r, &path) != nil || decodeJSONBody(r, &body) != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "invalid reconciliation request")
			return
		}
		if err := logic.NewActivityLogic(r.Context(), svcCtx).ReconcileActivityCollab(path.ParentItemType, path.ItemID, body); err != nil {
			writeActivityError(r, w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
