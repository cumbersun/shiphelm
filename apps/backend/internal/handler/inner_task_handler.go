package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type innerContractErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func writeInnerContractError(r *http.Request, w http.ResponseWriter, status int, message string) {
	httpx.WriteJsonCtx(r.Context(), w, status, innerContractErrorBody{
		Code:    status,
		Message: message,
		Data:    nil,
	})
}

func innerTaskHTTPStatus(err error) int {
	switch {
	case errors.Is(err, repo.ErrTaskNotFound):
		return http.StatusNotFound
	case errors.Is(err, repo.ErrTaskRepositoryNotConfigured):
		return http.StatusServiceUnavailable
	case err != nil && strings.Contains(err.Error(), "unsupported status"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func writeTaskAPIError(r *http.Request, w http.ResponseWriter, err error) {
	writeInnerContractError(r, w, innerTaskHTTPStatus(err), err.Error())
}

func GetInnerTaskHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.TaskPathRequest
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.TaskID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "task_id is required")
			return
		}
		resp, err := logic.NewInnerTaskLogic(r.Context(), svcCtx).GetTask(path.TaskID)
		if err != nil {
			writeTaskAPIError(r, w, err)
			return
		}
		if shouldRenderTaskPrompt(r) {
			platform := r.URL.Query().Get("prompt_platform")
			gatewayVersion := r.URL.Query().Get("prompt_version")
			userID, _ := logic.GetUserIDFromCtx(r.Context())
			userID = strings.TrimSpace(userID)
			if userID == "" {
				userID = strings.TrimSpace(r.Header.Get("X-User-Id"))
			}
			if userID == "" {
				metrics.IncGatewayPull("prompt", platform, http.StatusBadRequest)
				metrics.IncGatewayVersion("prompt", gatewayVersion)
				writeInnerContractError(r, w, http.StatusBadRequest, "X-User-Id header is required")
				return
			}
			prompt, err := logic.BuildRenderedTaskPrompt(
				r.Context(),
				svcCtx,
				path.TaskID,
				platform,
				gatewayVersion,
				userID,
			)
			if err != nil {
				metrics.IncGatewayPull("prompt", platform, innerTaskHTTPStatus(err))
				metrics.IncGatewayVersion("prompt", gatewayVersion)
				reportGatewayPullRole(svcCtx, userID)
				writeTaskAPIError(r, w, err)
				return
			}
			metrics.IncGatewayPull("prompt", platform, http.StatusOK)
			metrics.IncGatewayVersion("prompt", gatewayVersion)
			reportGatewayPullRole(svcCtx, userID)
			resp.RenderedPrompt = prompt
		}
		httpx.OkJsonCtx(r.Context(), w, types.GetTaskResp{
			Code:    http.StatusOK,
			Message: "success",
			Data:    *resp,
		})
	}
}

func UpdateInnerTaskStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.TaskPathRequest
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.TaskID) == "" {
			metrics.IncGatewayCallback("status", "4xx")
			writeInnerContractError(r, w, http.StatusBadRequest, "task_id is required")
			return
		}
		var req types.UpdateTaskStatusRequest
		if err := decodeJSONBody(r, &req); err != nil {
			metrics.IncGatewayCallback("status", "4xx")
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewInnerTaskLogic(r.Context(), svcCtx).UpdateTaskStatus(path.TaskID, req.Status, req.Note)
		if err != nil {
			writeTaskAPIError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, types.TaskStatusResp{
			Code:    http.StatusOK,
			Message: "success",
			Data:    *resp,
		})
	}
}

func SubmitInnerTaskResultHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.TaskPathRequest
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.TaskID) == "" {
			metrics.IncGatewayCallback("result", "4xx")
			writeInnerContractError(r, w, http.StatusBadRequest, "task_id is required")
			return
		}
		var req types.SubmitTaskResultRequest
		if err := decodeJSONBody(r, &req); err != nil {
			metrics.IncGatewayCallback("result", "4xx")
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewInnerTaskLogic(r.Context(), svcCtx).SubmitTaskResult(path.TaskID, req.ResultText, req.Summary, req.ArtifactIDs, req.Metadata)
		if err != nil {
			writeTaskAPIError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, types.TaskResultResp{
			Code:    http.StatusOK,
			Message: "success",
			Data:    *resp,
		})
	}
}

func GetInnerSkillContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.SkillPathRequest
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SkillID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "skill_id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).GetSkillContent(path.SkillID)
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				status = http.StatusNotFound
			}
			writeInnerContractError(r, w, status, err.Error())
			return
		}
		httpx.OkJsonCtx(r.Context(), w, innerContractErrorBody{
			Code:    http.StatusOK,
			Message: "success",
			Data:    resp,
		})
	}
}

func reportGatewayPullRole(svcCtx *svc.ServiceContext, userID string) {
	metrics.ObserveGatewayPullRole(userID, func(ctx context.Context, id string) ([]string, error) {
		if svcCtx == nil || svcCtx.UserRolesModel == nil {
			return nil, errors.New("user roles unavailable")
		}
		rows, err := svcCtx.UserRolesModel.FindActiveRoleListByUserID(ctx, id)
		if err != nil {
			return nil, err
		}
		keys := make([]string, 0, len(rows))
		for _, row := range rows {
			keys = append(keys, row.RoleKey)
		}
		return keys, nil
	})
}

func GetInnerTaskComponentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.TaskPathRequest
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.TaskID) == "" {
			metrics.IncGatewayPull("components", r.URL.Query().Get("platform"), http.StatusBadRequest)
			metrics.IncGatewayVersion("components", r.URL.Query().Get("version"))
			writeInnerContractError(r, w, http.StatusBadRequest, "task_id is required")
			return
		}
		userID := r.Header.Get("X-User-Id")
		platform := r.URL.Query().Get("platform")
		gatewayVersion := r.URL.Query().Get("version")
		if userID == "" {
			metrics.IncGatewayPull("components", platform, http.StatusBadRequest)
			metrics.IncGatewayVersion("components", gatewayVersion)
			writeInnerContractError(r, w, http.StatusBadRequest, "X-User-Id header is required")
			return
		}
		resp, err := logic.NewInnerTaskComponentsLogic(metrics.WithGatewayComponentsPull(r.Context()), svcCtx).GetTaskComponents(path.TaskID, platform, gatewayVersion, userID)
		if err != nil {
			metrics.IncGatewayPull("components", platform, innerTaskHTTPStatus(err))
			metrics.IncGatewayVersion("components", gatewayVersion)
			reportGatewayPullRole(svcCtx, userID)
			writeTaskAPIError(r, w, err)
			return
		}
		metrics.IncGatewayPull("components", platform, http.StatusOK)
		metrics.IncGatewayVersion("components", gatewayVersion)
		reportGatewayPullRole(svcCtx, userID)
		httpx.OkJsonCtx(r.Context(), w, types.GetTaskComponentsResp{
			Code:    http.StatusOK,
			Message: "success",
			Data:    *resp,
		})
	}
}
