package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type reviewWorkItemPath struct {
	WorkItemID string `path:"workItemId"`
}

type reviewRoundPath struct {
	WorkItemID string `path:"workItemId"`
	RoundID    string `path:"roundId"`
}

func GetRequirementReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		data, err := logic.GetRequirementReviewWorkItem(r.Context(), svcCtx, path.WorkItemID)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func RetryRequirementReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.RetryReviewRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeReviewValidationError(r, w, "请求内容格式不正确")
			return
		}
		data, err := logic.NewRequirementReviewLogic(r.Context(), svcCtx).Retry(path.WorkItemID, req.RoundID)
		writeReviewResult(r, w, http.StatusAccepted, data, err)
	}
}

func ConfirmRequirementReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.ConfirmReviewRequest
		if err := decodeJSONBody(r, &req); err != nil || strings.TrimSpace(req.RoundID) == "" {
			writeReviewValidationError(r, w, "缺少审查轮次 ID 或确认内容")
			return
		}
		data, err := logic.NewRequirementReviewLogic(r.Context(), svcCtx).Confirm(path.WorkItemID, req.RoundID, req.Values, req.ExpectedContent, req.ExpectedSites, req.ExpectedInfoFields)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func ListRequirementReviewRoundsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		offset, limit, err := parseReviewPagination(r.URL.Query())
		if err != nil {
			writeReviewValidationError(r, w, err.Error())
			return
		}
		data, err := logic.NewRequirementReviewLogic(r.Context(), svcCtx).ListRounds(path.WorkItemID, offset, limit)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func GetRequirementReviewRoundHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path reviewRoundPath
		if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" || path.RoundID == "" {
			writeReviewValidationError(r, w, "缺少审查任务 ID 或审查轮次 ID")
			return
		}
		data, err := logic.NewRequirementReviewLogic(r.Context(), svcCtx).GetRound(path.WorkItemID, path.RoundID)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func parseReviewWorkItemPath(r *http.Request, w http.ResponseWriter) (reviewWorkItemPath, bool) {
	var path reviewWorkItemPath
	if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" {
		writeReviewValidationError(r, w, "缺少审查任务 ID")
		return path, false
	}
	return path, true
}

func writeReviewResult(r *http.Request, w http.ResponseWriter, successStatus int, data any, err error) {
	if err == nil {
		writeLifecycleSuccess(r, w, successStatus, data)
		return
	}
	status, code, message, retryable := logic.ReviewErrorDetails(err)
	writeLifecycleErrorWithData(r, w, status, message, review.ReviewErrorData{Code: code, Retryable: retryable})
}
