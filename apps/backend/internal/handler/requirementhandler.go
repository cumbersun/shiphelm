package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func CreateRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateRequirementRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		l := logic.NewCreateRequirementLogic(r.Context(), svcCtx)
		resp, err := l.CreateRequirement(&req)
		if err != nil {
			if isRequirementClientError(err) {
				writeErrorCode(r, w, http.StatusBadRequest, classifyValidationErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.WriteJsonCtx(r.Context(), w, http.StatusCreated, resp)
	}
}

func ListRequirementsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ListRequirementsRequest
		if err := httpx.ParseForm(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidQueryParameters, "invalid query parameters")
			return
		}

		l := logic.NewListRequirementsLogic(r.Context(), svcCtx)
		resp, err := l.ListRequirements(&req)
		if err != nil {
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

func UpdateRequirementStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.RequirementPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingRequirementID, "requirement_id is required")
			return
		}

		var req types.UpdateRequirementStatusRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		l := logic.NewUpdateRequirementStatusLogic(r.Context(), svcCtx)
		resp, err := l.UpdateRequirementStatus(pathReq.RequirementID, &req)
		if err != nil {
			if err.Error() == "requirement not found" {
				writeErrorCode(r, w, http.StatusNotFound, errorCodeRequirementNotFound, err.Error())
				return
			}
			if errors.Is(err, logic.ErrRequirementCompleted) || errors.Is(err, logic.ErrRequirementTerminated) {
				writeErrorCode(r, w, http.StatusConflict, "conflict", err.Error())
				return
			}
			if isRequirementClientError(err) {
				writeErrorCode(r, w, http.StatusBadRequest, classifyValidationErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

func isRequirementClientError(err error) bool {
	msg := err.Error()
	return msg == "project_id is required" ||
		msg == "title is required" ||
		msg == "description is required" ||
		msg == "project not found" ||
		strings.HasPrefix(msg, "priority must be") ||
		strings.HasPrefix(msg, "expected_release_at") ||
		strings.HasPrefix(msg, "status must be")
}
