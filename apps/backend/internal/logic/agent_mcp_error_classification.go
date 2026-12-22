package logic

import (
	"errors"
	"net/http"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gorm.io/gorm"
)

// AgentMCPErrorClassification is the single error contract used by both the
// immediate HTTP response and the persisted action result.
type AgentMCPErrorClassification struct {
	Status  int
	Code    string
	Details any
}

func ClassifyAgentMCPError(err error) AgentMCPErrorClassification {
	var regionalFields regionalCreateFieldsError
	classification := AgentMCPErrorClassification{
		Status: http.StatusInternalServerError,
		Code:   "PLATFORM_5XX",
	}
	switch {
	case errors.Is(err, repo.ErrFeedbackVersionConflict):
		classification.Status = http.StatusConflict
		classification.Code = "OBJECT_VERSION_CONFLICT"
		var conflict *FeedbackVersionConflictError
		if errors.As(err, &conflict) {
			classification.Details = map[string]any{"current_version": conflict.CurrentVersion}
		}
	case errors.Is(err, ErrIterationForbidden):
		classification.Status = http.StatusForbidden
		classification.Code = "PERMISSION_DENIED"
	case errors.Is(err, ErrIterationNotFound):
		classification.Status = http.StatusNotFound
		classification.Code = "OBJECT_NOT_FOUND"
	case errors.Is(err, ErrIterationConflict), errors.Is(err, ErrIterationDuplicate):
		classification.Status = http.StatusConflict
		classification.Code = "BUSINESS_RULE_BLOCKED"
	case errors.Is(err, ErrFeedbackIdempotencyConflict):
		classification.Status = http.StatusConflict
		classification.Code = "IDEMPOTENCY_CONFLICT"
	case errors.Is(err, ErrFeedbackActionRequest):
		classification.Status = http.StatusBadRequest
		classification.Code = "VALIDATION_FAILED"
		var validation *FeedbackFieldValidationError
		if errors.As(err, &validation) {
			classification.Details = map[string]any{"fieldErrors": validation.Fields}
		}
	case errors.Is(err, ErrFeedbackActionDenied):
		classification.Status = http.StatusForbidden
		classification.Code = "PERMISSION_DENIED"
	case errors.Is(err, ErrFeedbackInvalidAction), errors.Is(err, ErrFeedbackAssociationScope):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "BUSINESS_RULE_BLOCKED"
	case errors.Is(err, ErrFeedbackReadDenied):
		classification.Status = http.StatusNotFound
		classification.Code = "OBJECT_NOT_FOUND"
	case errors.Is(err, ErrReleaseDashboardForbidden):
		classification.Status = http.StatusForbidden
		classification.Code = "PERMISSION_DENIED"
	case errors.Is(err, ErrFeedbackAuthenticationRequired):
		classification.Status = http.StatusUnauthorized
		classification.Code = "AUTH_REQUIRED"

	case errors.Is(err, ErrAgentArtifactNotFound), errors.Is(err, ErrNexusWikiReadAccessDenied):
		classification.Status = http.StatusNotFound
		classification.Code = "OBJECT_NOT_FOUND"
	case errors.Is(err, ErrAgentArtifactContentUnsupported):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "CONTENT_UNSUPPORTED"
	case errors.Is(err, ErrAgentArtifactDownloadTransportUnsupported):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "DOWNLOAD_TRANSPORT_UNSUPPORTED"
	case errors.Is(err, ErrAgentUploadTransportUnsupported):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "UPLOAD_TRANSPORT_UNSUPPORTED"
	case errors.Is(err, ErrAgentUploadNotFound):
		// 409 而不是 404：上传会话是存在的，缺的是对象本身。404 在本契约里
		// 唯一表示"不存在或无权访问"，两者混用会让 Agent 无法区分该重试还是该放弃。
		classification.Status = http.StatusConflict
		classification.Code = "UPLOAD_NOT_FOUND"
	case errors.Is(err, ErrAgentUploadIntegrityFailed):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "UPLOAD_INTEGRITY_FAILED"
	case errors.Is(err, ErrAgentArtifactStorageUnavailable):
		classification.Status = http.StatusServiceUnavailable
		classification.Code = "BACKEND_UNAVAILABLE"
	case errors.Is(err, ErrAgentReviewStale):
		// 409 而不是 422：轮次或产物变了，重新 review.get 之后再来一次是有意义的，
		// 是"暂时冲突"而不是"这个请求本身不对"。
		classification.Status = http.StatusConflict
		classification.Code = "REVIEW_STALE"
	case errors.Is(err, ErrAgentNotAReviewWorkItem):
		// 422 而不是 404：这个工作项确实存在、也看得见，只是它压根不是审查类工作项。
		// 回 404 会让模型以为是 ID 抄错了，然后一遍遍换 ID 重试。
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "NOT_A_REVIEW_WORK_ITEM"
	case errors.Is(err, ErrContextV2SearchNotReady):
		classification.Status = http.StatusServiceUnavailable
		classification.Code = "SEARCH_NOT_READY"
	case errors.Is(err, ErrContextV2SearchCursorInvalid):
		classification.Status = http.StatusBadRequest
		classification.Code = "SEARCH_CURSOR_INVALID"
	case errors.Is(err, ErrContextV2SearchCursorExpired):
		classification.Status = http.StatusGone
		classification.Code = "SEARCH_CURSOR_EXPIRED"
	case errors.Is(err, ErrContextV2EvidenceInvalid):
		classification.Status = http.StatusBadRequest
		classification.Code = "EVIDENCE_INVALID"
	case errors.Is(err, ErrContextV2EvidenceExpired):
		classification.Status = http.StatusGone
		classification.Code = "EVIDENCE_EXPIRED"
	case errors.Is(err, ErrContextV2RangeInvalid):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "RANGE_INVALID"
	case errors.Is(err, ErrContextCursorInvalid):
		classification.Status = http.StatusBadRequest
		classification.Code = "CURSOR_INVALID"
	case errors.Is(err, ErrContextCursorExpired):
		classification.Status = http.StatusGone
		classification.Code = "CURSOR_EXPIRED"
	case errors.Is(err, ErrContextObjectNotFoundOrForbidden):
		classification.Status = http.StatusNotFound
		classification.Code = "OBJECT_NOT_FOUND_OR_FORBIDDEN"
	case errors.Is(err, ErrContextStaleEvidence):
		classification.Status = http.StatusConflict
		classification.Code = "STALE_EVIDENCE"
	case errors.Is(err, ErrContextContentUnsupported):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "CONTENT_UNSUPPORTED"
	case errors.Is(err, ErrContextSourceUnavailable):
		classification.Status = http.StatusServiceUnavailable
		classification.Code = "SOURCE_UNAVAILABLE"
	case errors.Is(err, ErrAgentAuditWrite):
		classification.Code = "AUDIT_WRITE_FAILED"
	case errors.Is(err, productacceptance.ErrConflict):
		classification.Status = http.StatusConflict
		classification.Code = "OBJECT_VERSION_CONFLICT"
	case errors.Is(err, productacceptance.ErrMissingResultConfirmation):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "ACCEPTANCE_RESULT_CONFIRMATION_REQUIRED"
	case errors.Is(err, productacceptance.ErrInvalidState):
		classification.Status = http.StatusUnprocessableEntity
		classification.Code = "ACCEPTANCE_STATE_INVALID"
	case errors.Is(err, productacceptance.ErrForbidden), errors.Is(err, ErrMissionPermissionDenied):
		classification.Status = http.StatusForbidden
		classification.Code = "PERMISSION_DENIED"
	case errors.Is(err, productacceptance.ErrInvalidInput), errors.Is(err, ErrMissionInvalidInput):
		classification.Status = http.StatusBadRequest
		classification.Code = "VALIDATION_FAILED"
	case errors.Is(err, ErrRequirementNotFound), errors.Is(err, ErrBugNotFound), errors.Is(err, errBugDocumentNotFound), errors.Is(err, gorm.ErrRecordNotFound):
		classification.Status = http.StatusNotFound
		classification.Code = "OBJECT_NOT_FOUND"
	case errors.Is(err, ErrAgentBusinessRule), errors.Is(err, ErrProjectConflict),
		errors.Is(err, ErrRequirementTypeSwitchBusy), errors.Is(err, ErrRequirementTypeSwitchCooling), errors.Is(err, ErrRequirementDeleteRunning),
		errors.Is(err, ErrRequirementCompleted), errors.Is(err, ErrRequirementTerminated):
		classification.Status = http.StatusConflict
		classification.Code = "BUSINESS_RULE_BLOCKED"
		var blocked *AgentBusinessRuleBlockedError
		if errors.As(err, &blocked) {
			classification.Details = map[string]any{"blockers": blocked.Blockers}
		}
	// ErrProjectMaterialMimeNotAllowed 讲的是"调用方给的字节不是它声称的类型"，
	// 是标准的入参问题。它原本只在网页端 handler 里被映射成 4xx，agent 这条路上
	// 没人认它，于是落进 default 变成 5xx。
	// 2026-09-24 REQ-5209 实测的代价：codrive.image.upload 传一段纯文本冒充 PNG，
	// 模型收到的是 PLATFORM_5XX——它会当成服务端故障然后重试同样的坏输入，
	// 而 4xx 才能让它明白"是我传错了，换一张"。
	case errors.As(err, &regionalFields), errors.Is(err, ErrMissionInvalidInput), errors.Is(err, ErrAgentValidation), errors.Is(err, ErrProjectValidation),
		errors.Is(err, ErrProjectMaterialMimeNotAllowed), errors.Is(err, agentmcp.ErrInvalidActionID):
		classification.Status = http.StatusBadRequest
		classification.Code = "VALIDATION_FAILED"
		var rowErr *AgentBugBatchRowValidationError
		if errors.As(err, &rowErr) {
			classification.Details = map[string]any{"problems": rowErr.Problems}
		}
		var requirementRowErr *AgentRequirementBatchRowValidationError
		if errors.As(err, &requirementRowErr) {
			classification.Details = map[string]any{"problems": requirementRowErr.Problems}
		}
	case errors.Is(err, ErrAgentResponseTooLarge):
		classification.Status = http.StatusRequestEntityTooLarge
		classification.Code = "RESPONSE_TOO_LARGE"
	case errors.Is(err, ErrRequirementTypeSwitchExpired), errors.Is(err, ErrObjectVersionConflict), errors.Is(err, ErrWorkItemMutationConflict):
		classification.Status = http.StatusConflict
		classification.Code = "OBJECT_VERSION_CONFLICT"
	case errors.Is(err, ErrAgentActionNotFound):
		classification.Status = http.StatusNotFound
		classification.Code = "ACTION_NOT_FOUND"
	case errors.Is(err, ErrPermArtifactDelete), errors.Is(err, ErrPermRequirementDocumentDelete), errors.Is(err, ErrPermRequirementDelete), errors.Is(err, ErrPermRequirementTypeSwitch), errors.Is(err, ErrMissionPermissionDenied), errors.Is(err, ErrAgentRequirementPermissionDenied), errors.Is(err, ErrAgentWorkItemStatusPermissionDenied), errors.Is(err, ErrProjectPermissionDenied), errors.Is(err, ErrPermRequirementModify), errors.Is(err, ErrPermCardComplete), errors.Is(err, ErrPermUserGroupSpace), errors.Is(err, ErrPermSpaceCreate), errors.Is(err, ErrPermSpaceRead), errors.Is(err, ErrUserScheduleSpaceDenied):
		classification.Status = http.StatusForbidden
		classification.Code = "PERMISSION_DENIED"
	case errors.Is(err, model.ErrMissionNotFound), errors.Is(err, model.ErrNotFound), errors.Is(err, ErrProjectNotFound):
		classification.Status = http.StatusNotFound
		classification.Code = "OBJECT_NOT_FOUND"
	}
	return classification
}
