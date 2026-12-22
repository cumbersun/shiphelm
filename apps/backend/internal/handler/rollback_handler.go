package handler

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// RollbackCardHandler 回滚卡片
func RollbackCardHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.RollbackCardRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, "missing_requirement_id", "requirement_id and card_id are required")
			return
		}

		var req types.RollbackCardRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		// Validate required fields
		if req.RollbackReason == "" {
			writeErrorCode(r, w, http.StatusBadRequest, "REASON_REQUIRED", "reason_required")
			return
		}

		// 不做强制校验req.ReasonDetail为空
		if len(req.ReasonDetail) > 500 {
			writeErrorCode(r, w, http.StatusBadRequest, "REASON_REQUIRED", "reason_required")
			return
		}

		l := logic.NewRollbackCardLogic(r.Context(), svcCtx)
		result, err := l.RollbackCard(pathReq.ID, pathReq.CardID, string(req.RollbackReason), req.ReasonDetail)
		if err != nil {
			switch {
			case err.Error() == "card_not_done":
				writeErrorCode(r, w, http.StatusBadRequest, "CARD_NOT_DONE", "card_not_done")
			case err.Error() == "reason_required":
				writeErrorCode(r, w, http.StatusBadRequest, "REASON_REQUIRED", "reason_required")
			case strings.Contains(err.Error(), "需求已完成") || strings.Contains(err.Error(), "requirement_frozen"):
				writeErrorCode(r, w, http.StatusBadRequest, "REQUIREMENT_FROZEN", err.Error())
			case err.Error() == "requirement not found":
				writeErrorCode(r, w, http.StatusNotFound, errorCodeRequirementNotFound, err.Error())
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeErrorCode(r, w, http.StatusForbidden, "PERMISSION_DENIED", err.Error())
			default:
				writeError(r, w, http.StatusInternalServerError, "internal server error")
			}
			return
		}

		// 获取更新后的需求详情
		detailLogic := logic.NewLifecycleAPILogic(r.Context(), svcCtx)
		reqDetail, err := detailLogic.GetRequirement(pathReq.ID)
		if err != nil {
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, map[string]interface{}{
			"code":    200,
			"message": "success",
			"data": map[string]interface{}{
				"ok":              true,
				"requirement":     reqDetail,
				"affectedCardIds": result.AffectedCardIds,
			},
		})
	}
}

// RollbackCardPreviewHandler 回滚前置预览
func RollbackCardPreviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.RollbackPreviewRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, "missing_requirement_id", "requirement_id and card_id are required")
			return
		}

		l := logic.NewRollbackCardPreviewLogic(r.Context(), svcCtx)
		resp, err := l.RollbackCardPreview(pathReq.ID, pathReq.CardID)
		if err != nil {
			switch {
			case err.Error() == "requirement not found" || strings.Contains(err.Error(), "card not found"):
				writeErrorCode(r, w, http.StatusNotFound, "CARD_NOT_FOUND", "card not found")
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeErrorCode(r, w, http.StatusForbidden, "PERMISSION_DENIED", err.Error())
			default:
				writeError(r, w, http.StatusInternalServerError, "internal server error")
			}
			return
		}

		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, map[string]interface{}{
			"code":    200,
			"message": "success",
			"data":    resp,
		})
	}
}

// TerminateAndCreateRequirementHandler 终止并创建关联需求
func TerminateAndCreateRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.TerminateAndCreateRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, "missing_requirement_id", "requirement_id is required")
			return
		}

		var req types.TerminateAndCreateRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		if req.TerminateReason == "" || utf8.RuneCountInString(req.TerminateReason) > 500 {
			writeErrorCode(r, w, http.StatusBadRequest, "TERMINATE_REASON_REQUIRED", "terminate_reason_required")
			return
		}

		l := logic.NewTerminateAndCreateLogic(r.Context(), svcCtx)
		oldID, newID, newReq, err := l.TerminateAndCreate(pathReq.ID, req.TerminateReason)
		if err != nil {
			switch {
			case err.Error() == "terminate_reason_required":
				writeErrorCode(r, w, http.StatusBadRequest, "TERMINATE_REASON_REQUIRED", "terminate_reason_required")
			case errors.Is(err, logic.ErrRegionalReplacementDraftRequired):
				writeErrorCode(r, w, http.StatusBadRequest, "REGIONAL_REPLACEMENT_DRAFT_REQUIRED", err.Error())
			case err.Error() == "requirement_already_terminated":
				writeErrorCode(r, w, http.StatusBadRequest, "REQUIREMENT_ALREADY_TERMINATED", "requirement_already_terminated")
			case err.Error() == "requirement not found":
				writeErrorCode(r, w, http.StatusNotFound, errorCodeRequirementNotFound, err.Error())
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeErrorCode(r, w, http.StatusForbidden, "PERMISSION_DENIED", err.Error())
			default:
				writeError(r, w, http.StatusInternalServerError, "internal server error")
			}
			return
		}

		httpx.WriteJsonCtx(r.Context(), w, http.StatusCreated, map[string]interface{}{
			"code":    201,
			"message": "success",
			"data": map[string]interface{}{
				"oldRequirementId": oldID,
				"newRequirementId": newID,
				"newRequirement":   newReq,
			},
		})
	}
}

// GetAuditLogsHandler 查询审计日志
func GetAuditLogsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.AuditLogQuery
		if err := httpx.ParseForm(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidQueryParameters, "invalid query parameters")
			return
		}

		page := req.Page
		if page <= 0 {
			page = 1
		}
		pageSize := req.PageSize
		if pageSize <= 0 {
			pageSize = 20
		}
		if pageSize > 100 {
			pageSize = 100
		}

		l := logic.NewAuditLogLogic(r.Context(), svcCtx)
		list, total, err := l.ListAuditLogs(req.ResourceType, req.ResourceID, req.ActionType, page, pageSize)
		if err != nil {
			if errors.Is(err, logic.ErrFeedbackAuthenticationRequired) {
				writeErrorCode(r, w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
				return
			}
			if errors.Is(err, logic.ErrFeedbackResourceRequired) {
				writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidQueryParameters, err.Error())
				return
			}
			if strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限") {
				writeErrorCode(r, w, http.StatusForbidden, "PERMISSION_DENIED", err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, map[string]interface{}{
			"code":    200,
			"message": "success",
			"data": map[string]interface{}{
				"total":    total,
				"page":     page,
				"pageSize": pageSize,
				"list":     list,
			},
		})
	}
}
