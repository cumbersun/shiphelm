package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type qualityIssuePath struct {
	WorkItemID string `path:"workItemId"`
	FindingID  string `path:"findingId"`
}

type qualityRoundPath struct {
	WorkItemID string `path:"workItemId"`
	RoundID    string `path:"roundId"`
}

func GetRequirementQualityReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		data, err := logic.NewRequirementQualityReviewLogicFromRequest(r, svcCtx).Get(path.WorkItemID)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func ApplyRequirementQualityIssueHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path qualityIssuePath
		if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" || path.FindingID == "" {
			writeReviewValidationError(r, w, "缺少审查任务 ID 或问题 ID")
			return
		}
		var req review.ApplyQualityIssueRequest
		if err := decodeJSONBody(r, &req); err != nil || !validateQualityMutationGuard(req.QualityMutationGuard) {
			writeReviewValidationError(r, w, "审查状态参数不完整，请刷新后重试")
			return
		}
		data, err := logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).Apply(path.WorkItemID, path.FindingID, req.Changes, req.QualityMutationGuard)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func NotApplicableRequirementQualityIssueHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path qualityIssuePath
		if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" || path.FindingID == "" {
			writeReviewValidationError(r, w, "缺少审查任务 ID 或问题 ID")
			return
		}
		var req review.NotApplicableQualityIssueRequest
		if err := decodeJSONBody(r, &req); err != nil || strings.TrimSpace(req.Reason) == "" || !validateQualityMutationGuard(req.QualityMutationGuard) {
			writeReviewValidationError(r, w, "不适用原因或审查状态参数不完整")
			return
		}
		data, err := logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).NotApplicable(path.WorkItemID, path.FindingID, req.Reason, req.QualityMutationGuard)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func SaveManualRequirementQualityIssueHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path qualityIssuePath
		if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" || path.FindingID == "" {
			writeReviewValidationError(r, w, "缺少审查任务 ID 或问题 ID")
			return
		}
		var req review.SaveManualQualityIssueRequest
		if err := decodeJSONBody(r, &req); err != nil || strings.TrimSpace(req.Content) == "" || !validateQualityMutationGuard(req.QualityMutationGuard) {
			writeReviewValidationError(r, w, "编辑内容或审查状态参数不完整")
			return
		}
		data, err := logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).SaveManual(path.WorkItemID, path.FindingID, req)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func GetRequirementQualityReviewRoundHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path qualityRoundPath
		if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" || path.RoundID == "" {
			writeReviewValidationError(r, w, "缺少审查任务 ID 或审查轮次 ID")
			return
		}
		data, err := logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).GetRound(path.WorkItemID, path.RoundID)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func ConfirmAllRequirementQualityIssuesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return qualityReviewMutationHandler(svcCtx, false)
}

func StartQualityReviewLarkOAuthHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.QualityLarkOAuthStartRequest
		_ = decodeJSONBody(r, &req)
		data, err := logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).StartLarkOAuth(path.WorkItemID, req.ReturnPath)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func QualityReviewLarkOAuthCallbackHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).HandleLarkOAuthCallback(
			w, r, query.Get("code"), query.Get("state"), query.Get("error"),
		)
	}
}

func GetQualityReviewLarkAuthStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		data, err := logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).GetLarkAuthStatus(path.WorkItemID)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func ConfirmExternalQualityIssueHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path qualityIssuePath
		if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" || path.FindingID == "" {
			writeReviewValidationError(r, w, "缺少审查任务 ID 或问题 ID")
			return
		}
		var req review.ApplyQualityIssueRequest
		if err := decodeJSONBody(r, &req); err != nil || !validateQualityMutationGuard(req.QualityMutationGuard) {
			writeReviewValidationError(r, w, "审查状态参数不完整，请刷新后重试")
			return
		}
		data, err := logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).ConfirmExternalEdit(path.WorkItemID, path.FindingID, req.QualityMutationGuard)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func RetryRequirementQualityReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return qualityReviewMutationHandler(svcCtx, true)
}

func StartRequirementQualityReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.StartQualityReviewRequest
		if err := decodeJSONBody(r, &req); err != nil || strings.TrimSpace(req.ArtifactID) == "" {
			writeReviewValidationError(r, w, "请选择要审查的物料")
			return
		}
		data, err := logic.NewRequirementQualityReviewLogicFromRequest(r, svcCtx).Start(path.WorkItemID, req.ArtifactID)
		writeReviewResult(r, w, http.StatusAccepted, data, err)
	}
}

func ConfirmRequirementQualityFailureHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.ConfirmQualityFailureRequest
		if err := decodeJSONBody(r, &req); err != nil || strings.TrimSpace(req.CycleID) == "" {
			writeReviewValidationError(r, w, "审查状态参数不完整，请刷新后重试")
			return
		}
		data, err := logic.NewRequirementQualityReviewLogic(r.Context(), svcCtx).ConfirmFailure(path.WorkItemID, req)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}

func qualityReviewMutationHandler(svcCtx *svc.ServiceContext, retry bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path reviewWorkItemPath
		if err := httpx.ParsePath(r, &path); err != nil || path.WorkItemID == "" {
			writeReviewValidationError(r, w, "缺少审查任务 ID")
			return
		}
		var guard review.QualityMutationGuard
		if err := decodeJSONBody(r, &guard); err != nil {
			writeReviewValidationError(r, w, "审查状态参数不完整，请刷新后重试")
			return
		}
		validGuard := validateQualityMutationGuard(guard)
		if retry {
			validGuard = validateQualityRetryGuard(guard)
		}
		if !validGuard {
			writeReviewValidationError(r, w, "审查状态参数不完整，请刷新后重试")
			return
		}
		logicLayer := logic.NewRequirementQualityReviewLogicFromRequest(r, svcCtx)
		var data *review.QualityReviewViewResponse
		var err error
		if retry {
			data, err = logicLayer.Retry(path.WorkItemID, guard)
		} else {
			data, err = logicLayer.ConfirmAll(path.WorkItemID, guard)
		}
		writeReviewResult(r, w, http.StatusAccepted, data, err)
	}
}

func ReselectRequirementQualityReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path, ok := parseReviewWorkItemPath(r, w)
		if !ok {
			return
		}
		var req review.QualityReselectRequest
		if err := decodeJSONBody(r, &req); err != nil || strings.TrimSpace(req.CycleID) == "" || strings.TrimSpace(req.ArtifactID) == "" {
			writeReviewValidationError(r, w, "请选择有效 PRD 并刷新审查状态后重试")
			return
		}
		data, err := logic.NewRequirementQualityReviewLogicFromRequest(r, svcCtx).Reselect(path.WorkItemID, req)
		writeReviewResult(r, w, http.StatusAccepted, data, err)
	}
}
