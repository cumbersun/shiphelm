package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
	"gorm.io/gorm"
)

const schedulingBackfillPath = "/api/admin/requirements/scheduling-backfill-jobs"

func schedulingBackfillHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if user == "" || sc.RoleAssignmentsModel == nil {
			writeLifecycleError(r, w, http.StatusForbidden, "需要系统管理员权限")
			return
		}
		allowed, err := sc.RoleAssignmentsModel.IsSystemAdmin(r.Context(), user)
		if err != nil {
			writeLifecycleCause(r, w, 500, err)
			return
		}
		if !allowed {
			writeLifecycleError(r, w, 403, "需要系统管理员权限")
			return
		}
		api := logic.NewLifecycleAPILogic(r.Context(), sc)
		var job logic.SchedulingJob
		status := http.StatusOK
		if r.Method == http.MethodGet {
			var path struct {
				ID string `path:"id"`
			}
			if err := httpx.ParsePath(r, &path); err != nil {
				writeLifecycleError(r, w, 400, "任务 ID 无效")
				return
			}
			if _, err := uuid.Parse(path.ID); err != nil {
				writeLifecycleError(r, w, 400, "任务 ID 无效")
				return
			}
			job, err = api.SchedulingJob(path.ID)
		} else {
			var input struct {
				Mode string `json:"mode"`
			}
			key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			if decodeAgentMCPJSON(r, &input) != nil || (input.Mode != "preview" && input.Mode != "apply") || key == "" || len(key) > 160 {
				writeLifecycleError(r, w, 400, "需要 preview 或 apply 模式和有效的 Idempotency-Key")
				return
			}
			job, err = api.CreateSchedulingJob(input.Mode, key, user)
			status = http.StatusAccepted
		}
		switch {
		case errors.Is(err, logic.ErrSchedulingBackfillDisabled):
			writeLifecycleError(r, w, http.StatusServiceUnavailable, err.Error())
			return
		case errors.Is(err, logic.ErrSchedulingJobConflict):
			writeLifecycleError(r, w, 409, err.Error())
			return
		case errors.Is(err, gorm.ErrRecordNotFound):
			writeLifecycleError(r, w, 404, "任务不存在")
			return
		case err != nil:
			writeLifecycleCause(r, w, 500, err)
			return
		}
		if status == http.StatusAccepted {
			w.Header().Set("Location", schedulingBackfillPath+"/"+job.ID)
		}
		lifecyclehttp.WriteSuccess(w, r, status, job)
	}
}
