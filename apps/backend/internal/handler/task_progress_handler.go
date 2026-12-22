package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func writeTaskProgressError(r *http.Request, w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, taskprogress.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, taskprogress.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, taskprogress.ErrInvalidResult):
		status = http.StatusBadRequest
	case errors.Is(err, taskprogress.ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, taskprogress.ErrNotConfigured):
		status = http.StatusServiceUnavailable
	}
	writeInnerContractError(r, w, status, err.Error())
}

func GetTaskProgressWorkItemContextHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			WorkItemID string `path:"workItemId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.WorkItemID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "workItemId is required")
			return
		}
		if svcCtx == nil || svcCtx.TaskProgress == nil {
			writeTaskProgressError(r, w, taskprogress.ErrNotConfigured)
			return
		}
		result, err := svcCtx.TaskProgress.GetWorkItemContext(r.Context(), path.WorkItemID, r.URL.Query().Get("userId"))
		if err != nil {
			writeTaskProgressError(r, w, err)
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, result)
	}
}

func GetTaskProgressRequirementContextHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			RequirementID string `path:"requirementId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.RequirementID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "requirementId is required")
			return
		}
		if svcCtx == nil || svcCtx.TaskProgress == nil {
			writeTaskProgressError(r, w, taskprogress.ErrNotConfigured)
			return
		}
		result, err := svcCtx.TaskProgress.GetRequirementContext(r.Context(), path.RequirementID)
		if err != nil {
			writeTaskProgressError(r, w, err)
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, result)
	}
}

func GetTaskProgressDailyRefreshHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
		if svcCtx == nil || svcCtx.TaskProgress == nil {
			writeTaskProgressError(r, w, taskprogress.ErrNotConfigured)
			return
		}
		result, err := svcCtx.TaskProgress.DailyRefresh(r.Context(), r.URL.Query().Get("localDate"), r.URL.Query().Get("cursor"), pageSize)
		if err != nil {
			writeTaskProgressError(r, w, err)
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, result)
	}
}

func PostTaskProgressManualReplayHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			WorkItemID string `path:"workItemId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.WorkItemID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "workItemId is required")
			return
		}
		if svcCtx == nil || svcCtx.TaskProgress == nil {
			writeTaskProgressError(r, w, taskprogress.ErrNotConfigured)
			return
		}
		if err := svcCtx.TaskProgress.EnqueueManualReplay(r.Context(), path.WorkItemID); err != nil {
			writeTaskProgressError(r, w, err)
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusAccepted, map[string]any{"accepted": true, "workItemId": path.WorkItemID})
	}
}

func PutTaskProgressResultHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			WorkItemID string `path:"workItemId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.WorkItemID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "workItemId is required")
			return
		}
		var request taskprogress.ResultRequest
		if err := decodeJSONBody(r, &request); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if svcCtx == nil || svcCtx.TaskProgress == nil {
			writeTaskProgressError(r, w, taskprogress.ErrNotConfigured)
			return
		}
		result, err := svcCtx.TaskProgress.PutResult(r.Context(), path.WorkItemID, request)
		if err != nil {
			writeTaskProgressError(r, w, err)
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, result)
	}
}

func PutTaskProgressFeedbackHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			CommentID string `path:"commentId"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.CommentID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "commentId is required")
			return
		}
		userID, err := resolveWorkbenchUserID(r, svcCtx)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		var request taskprogress.FeedbackRequest
		if err := decodeJSONBody(r, &request); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if svcCtx == nil || svcCtx.TaskProgress == nil {
			writeLifecycleError(r, w, http.StatusServiceUnavailable, taskprogress.ErrNotConfigured.Error())
			return
		}
		bugReadable := func(id string) error {
			if err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).EnsureBugReadable(id); err != nil {
				return taskprogress.ErrForbidden
			}
			return nil
		}
		if err := svcCtx.TaskProgress.PutFeedback(r.Context(), path.CommentID, userID, request, bugReadable); err != nil {
			status := http.StatusInternalServerError
			switch {
			case errors.Is(err, taskprogress.ErrInvalidResult):
				status = http.StatusBadRequest
			case errors.Is(err, taskprogress.ErrForbidden):
				status = http.StatusForbidden
			case errors.Is(err, taskprogress.ErrNotFound):
				status = http.StatusNotFound
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"commentId": path.CommentID, "value": request.Value})
	}
}
