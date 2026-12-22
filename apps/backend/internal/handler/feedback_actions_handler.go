package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"gateai_aicp/apps/backend/internal/feedback"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
)

func ExecuteFeedbackActionHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if actor, err := logic.GetUserIDFromCtx(r.Context()); err != nil || actor == "" {
			writeErrorCode(r, w, 401, "UNAUTHORIZED", "authentication required")
			return
		}
		key, err := feedback.IdempotencyKey(r.Header.Get("Idempotency-Key"), r.Header.Get("X-Operation-Id"))
		if err != nil {
			writeErrorCode(r, w, 400, "INVALID_REQUEST", "stable operation key required")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil {
			writeErrorCode(r, w, 400, "INVALID_REQUEST", "invalid feedback action body")
			return
		}
		fingerprint, err := feedback.RequestFingerprint(r.Method, r.URL.EscapedPath(), body)
		if err != nil {
			writeErrorCode(r, w, 400, "INVALID_REQUEST", "invalid feedback action body")
			return
		}
		var request logic.FeedbackActionRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeErrorCode(r, w, 400, "INVALID_REQUEST", "invalid feedback action fields")
			return
		}
		result, err := logic.ExecuteFeedbackAction(logic.WithFeedbackNotificationOrigin(r.Context(), r.Header.Get("Origin")), service, pathvar.Vars(r)["id"], key, fingerprint, request)
		if err != nil {
			writeFeedbackMutationError(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, result)
	}
}

func writeFeedbackMutationError(w http.ResponseWriter, r *http.Request, err error) {
	var conflict *logic.FeedbackVersionConflictError
	var validation *logic.FeedbackFieldValidationError
	switch {
	case errors.Is(err, logic.ErrFeedbackChatConfiguration):
		writeErrorCode(r, w, 503, "SERVICE_UNAVAILABLE", logic.ErrFeedbackChatConfiguration.Error())
	case errors.As(err, &validation):
		httpx.WriteJsonCtx(r.Context(), w, 400, map[string]any{"code": 400, "errorCode": "FIELD_VALIDATION_ERROR", "message": "请检查填写内容", "data": map[string]any{"fieldErrors": validation.Fields}})
	case errors.As(err, &conflict):
		httpx.WriteJsonCtx(r.Context(), w, 409, map[string]any{"code": 409, "errorCode": "VERSION_CONFLICT", "message": "feedback was updated; reload and retry", "data": map[string]any{"currentVersion": conflict.CurrentVersion}})
	case errors.Is(err, logic.ErrFeedbackIdempotencyConflict):
		writeErrorCode(r, w, 409, "OPERATION_CONFLICT", "operation key was used for different content")
	case errors.Is(err, logic.ErrFeedbackInvalidAction):
		writeErrorCode(r, w, 409, "INVALID_ACTION", "action is not allowed at current node")
	case errors.Is(err, logic.ErrFeedbackAuthenticationRequired):
		writeErrorCode(r, w, 401, "UNAUTHORIZED", "authentication required")
	case errors.Is(err, logic.ErrPermSpaceCreate):
		writeErrorCode(r, w, http.StatusForbidden, "PERMISSION_DENIED", logic.ErrPermSpaceCreate.Error())
	case errors.Is(err, logic.ErrFeedbackReadDenied), errors.Is(err, logic.ErrFeedbackActionDenied), errors.Is(err, logic.ErrAgentRequirementPermissionDenied), errors.Is(err, logic.ErrAgentBugPermissionDenied), errors.Is(err, logic.ErrAgentProjectPermissionDenied), errors.Is(err, gorm.ErrRecordNotFound):
		writeErrorCode(r, w, 403, "PERMISSION_DENIED", "permission denied")
	case errors.Is(err, logic.ErrFeedbackActionRequest), errors.Is(err, logic.ErrFeedbackAssociationScope), errors.Is(err, logic.ErrFeedbackRequirementOperationRequired), errors.Is(err, feedback.ErrIdempotencyKeyRequired):
		writeErrorCode(r, w, 400, "INVALID_REQUEST", "invalid feedback action request")
	case errors.Is(err, repo.ErrFeedbackTransactionRequired):
		writeErrorCode(r, w, 503, "SERVICE_UNAVAILABLE", "feedback write service unavailable")
	default:
		writeError(r, w, 500, "failed to execute feedback action")
	}
}
