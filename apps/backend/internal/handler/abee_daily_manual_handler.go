package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type abeeDailyManualTriggerRequest struct {
	WindowStart string `json:"window_start"`
	WindowEnd   string `json:"window_end"`
}

func abeeDailyManualRouteEnabled(svcCtx *svc.ServiceContext) bool {
	return svcCtx != nil && strings.EqualFold(strings.TrimSpace(svcCtx.Config.Mode), "test") &&
		svcCtx.Config.LarkAbee.DailySummaryManualTriggerEnabled && !svcCtx.Config.LarkAbee.DailySummaryDebugAllAutoChatsEnabled
}

// The route is registered only in test while enabled. Authorization then
// checks a real logged-in Codrive user against the Nacos allowlist.
func authorizeAbeeDailyManual(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext) bool {
	if !abeeDailyManualRouteEnabled(svcCtx) {
		http.NotFound(w, r)
		return false
	}
	userID, err := logic.GetUserIDFromCtx(r.Context())
	if err != nil || strings.TrimSpace(userID) == "" {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "login is required")
		return false
	}
	if svcCtx.UsersModel == nil {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "UNAVAILABLE", "user directory is unavailable")
		return false
	}
	user, err := svcCtx.UsersModel.FindOne(r.Context(), userID)
	if err != nil || user == nil || user.DeletedAt.Valid || !logic.AbeeDailyManualTriggerUserAllowed(user.UserKey, svcCtx.Config.LarkAbee.DailySummaryManualTriggerUserKeys) {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "FORBIDDEN", "manual daily trigger is not allowed for this user")
		return false
	}
	return true
}

func PostAbeeDailyManualTestRunHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !authorizeAbeeDailyManual(w, r, svcCtx) {
			return
		}
		if svcCtx.DefaultDB == nil || svcCtx.LarkAbeeOpenAPIClient == nil || !svcCtx.LarkAbeeOpenAPIClient.Ready() {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "UNAVAILABLE", "daily test worker dependencies are unavailable")
			return
		}
		var body abeeDailyManualTriggerRequest
		if r.Body != nil {
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "invalid JSON request")
				return
			}
			var extra any
			if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "request must contain one JSON object")
				return
			}
		}
		conf := svcCtx.Config.LarkAbee
		run, _, err := logic.BuildAbeeDailyManualDebugRun(time.Now(), "test", conf, body.WindowStart, body.WindowEnd)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		appID := strings.TrimSpace(conf.AppID)
		jobs := repo.NewAbeeDailySummaryJobRepository(svcCtx.DefaultDB)
		created, err := logic.EnqueueAbeeDailyDebugJob(r.Context(), svcCtx.LarkAbeeOpenAPIClient, jobs, run, appID, conf.DailySummaryTestChatID)
		if err != nil {
			logx.Errorf("[abee-daily-manual] enqueue failed: run_id=%s err=%v", run.RunID, err)
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "UNAVAILABLE", "daily test run could not be queued")
			return
		}
		job, found, err := repo.ReadAbeeDailyManualJob(r.Context(), svcCtx.DefaultDB, "test", appID, strings.TrimSpace(conf.DailySummaryTestChatID), run.RunID)
		if err != nil || !found {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "queued daily test run could not be read")
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusAccepted, abeeDailyManualJobResponse(job, created))
	}
}

func GetAbeeDailyManualTestRunHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !authorizeAbeeDailyManual(w, r, svcCtx) {
			return
		}
		if svcCtx.DefaultDB == nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "UNAVAILABLE", "daily test database is unavailable")
			return
		}
		conf := svcCtx.Config.LarkAbee
		prefix, err := logic.AbeeDailyManualRunPrefix("test", conf)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		runID := strings.TrimSpace(r.URL.Query().Get("run_id"))
		if !strings.HasPrefix(runID, prefix+"-") || len(runID) > 100 {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "valid manual run_id is required")
			return
		}
		job, found, err := repo.ReadAbeeDailyManualJob(r.Context(), svcCtx.DefaultDB, "test", strings.TrimSpace(conf.AppID), strings.TrimSpace(conf.DailySummaryTestChatID), runID)
		if err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "daily test run could not be read")
			return
		}
		if !found {
			http.NotFound(w, r)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, abeeDailyManualJobResponse(job, false))
	}
}

func abeeDailyManualJobResponse(job repo.AbeeDailySummaryJob, created bool) map[string]any {
	return map[string]any{
		"job_id": job.ID, "run_id": job.DebugRunID, "created": created,
		"status": job.Status, "phase": job.Phase, "attempt_count": job.AttemptCount,
		"no_publish_reason": job.NoPublishReason, "last_error_code": job.LastErrorCode,
		"window_start": job.WindowStart.Format(time.RFC3339), "window_end": job.WindowEnd.Format(time.RFC3339),
	}
}
