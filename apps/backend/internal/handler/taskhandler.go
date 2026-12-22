package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

const (
	errorCodeInvalidRequest         = "invalid_request"
	errorCodeInvalidJSONBody        = "invalid_json_body"
	errorCodeInvalidQueryParameters = "invalid_query_parameters"
	errorCodeAuthRequired           = "auth_required"
	errorCodeMissingTaskID          = "missing_task_id"
	errorCodeMissingRequirementID   = "missing_requirement_id"
	errorCodeMissingResourceID      = "missing_resource_id"
	errorCodeMissingResourceCardID  = "missing_resource_card_id"
	errorCodeMissingProjectID       = "missing_project_id"
	errorCodeMissingTitle           = "missing_title"
	errorCodeMissingDescription     = "missing_description"
	errorCodeMissingResultText      = "missing_result_text"
	errorCodeInvalidPriority        = "invalid_priority"
	errorCodeInvalidStatus          = "invalid_status"
	errorCodeInvalidReleaseTime     = "invalid_expected_release_at"
	errorCodeProjectNotFound        = "project_not_found"
	errorCodeRequirementNotFound    = "requirement_not_found"
	errorCodeTaskNotFound           = "task_not_found"
	errorCodeCardNotFound           = "card_not_found"
	errorCodeDatabaseNotConfigured  = "database_not_configured"
	errorCodeTaskRepoNotConfigured  = "task_repository_not_configured"
	errorCodeInternalServerError    = "internal_server_error"
)

type errorResponse struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func GetTaskHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.TaskPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingTaskID, "task id is required")
			return
		}

		l := logic.NewGetTaskLogic(r.Context(), svcCtx)
		resp, err := l.GetTask(pathReq.TaskID)
		if err != nil {
			if errors.Is(err, repo.ErrTaskNotFound) {
				writeErrorCode(r, w, http.StatusNotFound, errorCodeTaskNotFound, err.Error())
				return
			}

			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		if shouldRenderTaskPrompt(r) {
			userID, err := logic.GetUserIDFromCtx(r.Context())
			if err != nil {
				writeErrorCode(r, w, http.StatusUnauthorized, errorCodeAuthRequired, "user not authenticated")
				return
			}
			prompt, err := logic.BuildRenderedTaskPrompt(
				r.Context(),
				svcCtx,
				pathReq.TaskID,
				r.URL.Query().Get("prompt_platform"),
				r.URL.Query().Get("prompt_version"),
				userID,
			)
			if err != nil {
				writeError(r, w, http.StatusInternalServerError, err.Error())
				return
			}
			resp.RenderedPrompt = prompt
		}

		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

func shouldRenderTaskPrompt(r *http.Request) bool {
	query := r.URL.Query()
	if query.Get("render_prompt") == "1" {
		return true
	}
	return strings.TrimSpace(query.Get("prompt_platform")) != "" || strings.TrimSpace(query.Get("prompt_version")) != ""
}

func UpdateTaskStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.TaskPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingTaskID, "task id is required")
			return
		}

		var req types.UpdateTaskStatusRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		l := logic.NewUpdateTaskStatusLogic(r.Context(), svcCtx)
		resp, err := l.UpdateTaskStatus(pathReq.TaskID, &req)
		if err != nil {
			if errors.Is(err, repo.ErrTaskNotFound) {
				writeErrorCode(r, w, http.StatusNotFound, errorCodeTaskNotFound, err.Error())
				return
			}
			if errors.Is(err, repo.ErrTaskRepositoryNotConfigured) {
				writeErrorCode(r, w, http.StatusInternalServerError, errorCodeTaskRepoNotConfigured, "task repository is not configured")
				return
			}

			if isClientError(err) {
				writeErrorCode(r, w, http.StatusBadRequest, classifyValidationErrorCode(err), err.Error())
				return
			}

			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

func SubmitTaskResultHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.TaskPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingTaskID, "task id is required")
			return
		}

		var req types.SubmitTaskResultRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		l := logic.NewSubmitTaskResultLogic(r.Context(), svcCtx)
		resp, err := l.SubmitTaskResult(pathReq.TaskID, &req)
		if err != nil {
			if errors.Is(err, repo.ErrTaskNotFound) {
				writeErrorCode(r, w, http.StatusNotFound, errorCodeTaskNotFound, err.Error())
				return
			}
			if errors.Is(err, repo.ErrTaskRepositoryNotConfigured) {
				writeErrorCode(r, w, http.StatusInternalServerError, errorCodeTaskRepoNotConfigured, "task repository is not configured")
				return
			}

			if isClientError(err) {
				writeErrorCode(r, w, http.StatusBadRequest, classifyValidationErrorCode(err), err.Error())
				return
			}

			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

func writeError(r *http.Request, w http.ResponseWriter, code int, message string) {
	writeErrorCode(r, w, code, defaultErrorCode(code), message)
}

func writeErrorCode(r *http.Request, w http.ResponseWriter, status int, code string, message string) {
	httpx.WriteJsonCtx(r.Context(), w, status, errorResponse{
		Code:    code,
		Message: message,
	})
}

func decodeJSONBody(r *http.Request, v any) error {
	if r.Body == nil || r.ContentLength == 0 {
		return nil
	}

	decoder := json.NewDecoder(io.LimitReader(r.Body, 8<<20))
	if err := decoder.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}

	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing content")
	}

	return nil
}

func isClientError(err error) bool {
	message := err.Error()
	return message == "status is required" ||
		message == "result_text is required" ||
		strings.HasPrefix(message, "unsupported status:")
}

func defaultErrorCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return errorCodeInvalidRequest
	case http.StatusNotFound:
		return errorCodeMissingResourceID
	default:
		return errorCodeInternalServerError
	}
}

func classifyValidationErrorCode(err error) string {
	message := err.Error()
	switch {
	case message == "project_id is required" || message == "projectId is required":
		return errorCodeMissingProjectID
	case message == "title is required":
		return errorCodeMissingTitle
	case message == "description is required":
		return errorCodeMissingDescription
	case message == "result_text is required":
		return errorCodeMissingResultText
	case message == "project not found":
		return errorCodeProjectNotFound
	case message == "requirement not found":
		return errorCodeRequirementNotFound
	case message == "task not found":
		return errorCodeTaskNotFound
	case message == "card not found":
		return errorCodeCardNotFound
	case message == "database not configured":
		return errorCodeDatabaseNotConfigured
	case strings.HasPrefix(message, "priority must be"):
		return errorCodeInvalidPriority
	case strings.HasPrefix(message, "expected_release_at"):
		return errorCodeInvalidReleaseTime
	case message == "status is required" || strings.HasPrefix(message, "unsupported status:") || strings.HasPrefix(message, "status must be"):
		return errorCodeInvalidStatus
	default:
		return errorCodeInternalServerError
	}
}

// CreateTaskHandler 通用 task 创建（不依赖 requirement/card）
func CreateTaskHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateTaskReq
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		l := logic.NewTaskLogic(r.Context(), svcCtx)
		resp, err := l.Create(&req)
		if err != nil {
			if err.Error() == "workItemId is required" {
				writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}
