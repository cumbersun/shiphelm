package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type collaborationCyclePath struct {
	WorkItemID string `path:"workItemId"`
	CycleID    string `path:"cycleId"`
}

func GetCollaborationAssessmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		data, err := logic.NewCollaborationAssessmentLogic(r.Context(), svcCtx).Get(path.WorkItemID)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func ConfirmCollaborationAssessmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.CollaborationConfirmRequest
		if err := decodeJSONBody(r, &req); err != nil || req.CycleID == "" || req.RoundID == "" || req.SourceArtifactID == "" || req.SourceArtifactChecksum == "" || req.SourceContentHash == "" {
			writeReviewValidationError(r, w, "确认参数不完整，请刷新后重试")
			return
		}
		data, err := logic.NewCollaborationAssessmentLogic(r.Context(), svcCtx).Confirm(path.WorkItemID, req)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func ConfirmFailedCollaborationManuallyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.CollaborationConfirmRequest
		if err := decodeJSONBody(r, &req); err != nil || req.CycleID == "" || req.SourceArtifactID == "" || req.SourceArtifactChecksum == "" || req.SourceContentHash == "" {
			writeReviewValidationError(r, w, "人工确认参数不完整，请刷新后重试")
			return
		}
		data, err := logic.NewCollaborationAssessmentLogic(r.Context(), svcCtx).ConfirmFailedManually(path.WorkItemID, req)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func RetryCollaborationAssessmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.CollaborationRetryRequest
		if err := decodeJSONBody(r, &req); err != nil || req.CycleID == "" || req.SourceArtifactID == "" || req.SourceArtifactChecksum == "" {
			writeReviewValidationError(r, w, "重试参数不完整，请刷新后重试")
			return
		}
		data, err := logic.NewCollaborationAssessmentLogic(r.Context(), svcCtx).Retry(path.WorkItemID, req)
		writeReviewResult(r, w, http.StatusAccepted, data, err)
	}
}

func GetCollaborationAssessmentCycleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path collaborationCyclePath
		if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" || path.CycleID == "" {
			writeReviewValidationError(r, w, "缺少协同确认任务 ID 或周期 ID")
			return
		}
		data, err := logic.NewCollaborationAssessmentLogic(r.Context(), svcCtx).GetCycle(path.WorkItemID, path.CycleID)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}
