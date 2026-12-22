package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
	"gorm.io/gorm"
)

func ResourcePoolSyncTriggerHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !resourcePoolAuthorized(r, svcCtx) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "RESOURCE_POOL_FORBIDDEN", "resource pool permission required")
			return
		}
		if svcCtx == nil || svcCtx.ResourcePoolSyncService == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "RESOURCE_POOL_SYNC_UNAVAILABLE", "resource pool sync is unavailable")
			return
		}
		runID, err := svcCtx.ResourcePoolSyncService.Trigger(r.Context(), repo.ResourcePoolSyncTriggerManual)
		if err != nil {
			status, code := http.StatusInternalServerError, "RESOURCE_POOL_SYNC_FAILED"
			if strings.Contains(strings.ToLower(err.Error()), "running") || strings.Contains(strings.ToLower(err.Error()), "lock") {
				status, code = http.StatusConflict, "RESOURCE_POOL_SYNC_IN_PROGRESS"
			}
			lifecyclehttp.WriteErrorWithStringCode(w, r, status, code, err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusAccepted, map[string]string{"runId": runID.String()})
	}
}

func ResourcePoolSyncRunStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !resourcePoolAuthorized(r, svcCtx) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "RESOURCE_POOL_FORBIDDEN", "resource pool permission required")
			return
		}
		if svcCtx == nil || svcCtx.ResourcePoolSyncService == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "RESOURCE_POOL_SYNC_UNAVAILABLE", "resource pool sync is unavailable")
			return
		}
		var path struct {
			RunID string `path:"runId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.RunID) == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_RUN_ID", "runId is required")
			return
		}
		id, err := uuid.Parse(path.RunID)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "INVALID_RUN_ID", "runId is invalid")
			return
		}
		run, err := svcCtx.ResourcePoolSyncService.GetRun(r.Context(), id)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "RUN_NOT_FOUND", "sync run not found")
				return
			}
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "RESOURCE_POOL_SYNC_STATUS_FAILED", err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, run)
	}
}

func ResourcePoolLatestSyncRunHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !resourcePoolAuthorized(r, svcCtx) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "RESOURCE_POOL_FORBIDDEN", "resource pool permission required")
			return
		}
		if svcCtx == nil || svcCtx.ResourcePoolSyncRunsRepo == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "RESOURCE_POOL_SYNC_UNAVAILABLE", "resource pool sync is unavailable")
			return
		}
		run, err := svcCtx.ResourcePoolSyncRunsRepo.FindLatestSuccessful(r.Context())
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "RESOURCE_POOL_SYNC_STATUS_FAILED", err.Error())
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, run)
	}
}
