package handler

import (
	"errors"
	"net/http"
	"strconv"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type missionPath struct {
	ID string `path:"id"`
}

func CreateMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateMissionRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewMissionService(r.Context(), svcCtx).Create(&req)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func ListMissionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		pageSize, _ := strconv.Atoi(q.Get("pageSize"))
		req := &types.MissionListQuery{
			TaskType: q.Get("taskType"), AcceptanceResult: q.Get("acceptanceResult"),
			SpaceID:        firstNonEmptyQuery(q, "spaceId", "space_id"),
			Page:           page,
			PageSize:       pageSize,
			Keyword:        q.Get("keyword"),
			Priority:       q.Get("priority"),
			Status:         q.Get("status"),
			IterationID:    q.Get("iterationId"),
			AssigneeUserID: q.Get("assigneeUserId"),
			BusinessID:     q.Get("businessId"),
		}
		resp, err := logic.NewMissionService(r.Context(), svcCtx).List(req)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id")
			return
		}
		resp, err := logic.NewMissionService(r.Context(), svcCtx).Get(path.ID)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PatchMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id")
			return
		}
		var req types.PatchMissionRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewMissionService(r.Context(), svcCtx).Patch(path.ID, &req)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id")
			return
		}
		if err := logic.NewMissionService(r.Context(), svcCtx).Delete(path.ID); err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}

// CreateMissionTaskHandler POST /api/missions/:id/tasks
// 新入口：INSERT requirement_tasks（需求/节点/工作项为空）+ INSERT task_owner_bindings。
// 不改历史 POST /api/tasks，也不写 artifacts_owner_bindings。
func CreateMissionTaskHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id")
			return
		}
		var req types.CreateMissionTaskRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewMissionTaskService(r.Context(), svcCtx).Create(path.ID, req)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func writeMissionError(r *http.Request, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, productacceptance.ErrInvalidInput):
		writeLifecycleCause(r, w, http.StatusBadRequest, err)
	case errors.Is(err, productacceptance.ErrConflict):
		writeLifecycleCause(r, w, http.StatusConflict, err)
	case errors.Is(err, productacceptance.ErrForbidden):
		writeLifecycleCause(r, w, http.StatusForbidden, err)
	case errors.Is(err, productacceptance.ErrInvalidState), errors.Is(err, productacceptance.ErrMissingResultConfirmation), errors.Is(err, productacceptance.ErrSnapshotEvidenceUnavailable):
		writeLifecycleCause(r, w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeLifecycleCause(r, w, http.StatusNotFound, err)
	case errors.Is(err, logic.ErrMissionPermissionDenied):
		writeLifecycleCause(r, w, http.StatusForbidden, err)
	case errors.Is(err, logic.ErrMissionInvalidInput):
		writeLifecycleCause(r, w, http.StatusBadRequest, err)
	case errors.Is(err, model.ErrMissionNotFound):
		writeLifecycleCause(r, w, http.StatusNotFound, err)
	default:
		writeLifecycleInternalError(r, w, err)
	}
}
