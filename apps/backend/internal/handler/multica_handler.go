package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
)

type multicaWorkItemPath struct {
	ID string `path:"id"`
}
type multicaCredentialRequest struct {
	Token string `json:"token"`
}
type multicaIssueRequest struct {
	WorkspaceID      string  `json:"workspace_id"`
	WorkspaceSlug    string  `json:"workspace_slug"`
	AgentID          string  `json:"agent_id"`
	ProjectID        *string `json:"project_id"`
	StartImmediately bool    `json:"start_immediately"`
}

type multicaStatusWebhookService interface {
	UpdateStatusFromWebhook(context.Context, string, logic.MulticaStatusWebhookRequest) (logic.MulticaStatusWebhookResult, error)
}

func multicaUserID(r *http.Request) string {
	v, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	return strings.TrimSpace(v)
}

func multicaPathID(r *http.Request) string {
	var path multicaWorkItemPath
	if err := httpx.ParsePath(r, &path); err == nil && strings.TrimSpace(path.ID) != "" {
		return strings.TrimSpace(path.ID)
	}
	return strings.TrimSpace(r.PathValue("id"))
}
func multicaService(svcCtx *svc.ServiceContext, w http.ResponseWriter, r *http.Request) (*logic.MulticaService, bool) {
	service, err := logic.NewMulticaService(svcCtx)
	if err != nil {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "MULTICA_DISABLED", err.Error())
		return nil, false
	}
	if svcCtx.DefaultDB == nil {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "BACKEND_UNAVAILABLE", "database not configured")
		return nil, false
	}
	return service, true
}
func multicaError(w http.ResponseWriter, r *http.Request, err error) {
	var upstream *multica.Error
	if errors.As(err, &upstream) {
		logx.WithContext(r.Context()).Errorf(
			"[multica] upstream request failed status=%d code=%q message=%q",
			upstream.Status,
			upstream.Code,
			upstream.Message,
		)
	}
	detail := ""
	if upstream != nil {
		detail = upstream.PublicMessage
	}
	writeError := func(status int, code, message string) {
		lifecyclehttp.WriteErrorWithStringCodeDetail(w, r, status, code, message, detail)
	}
	if errors.Is(err, logic.ErrAgentBugPermissionDenied) || errors.Is(err, logic.ErrAgentRequirementPermissionDenied) {
		writeError(http.StatusForbidden, "MULTICA_FORBIDDEN", "您没有权限操作此 Bug 的 Multica 信息")
		return
	}
	if errors.Is(err, logic.ErrMulticaBugNotExecutable) {
		writeError(http.StatusConflict, "MULTICA_BUG_NOT_EXECUTABLE", "当前 Bug 状态不可执行")
		return
	}
	if errors.Is(err, logic.ErrBugNotFound) {
		writeError(http.StatusNotFound, "BUG_NOT_FOUND", "Bug 不存在")
		return
	}
	if errors.Is(err, logic.ErrMissionPermissionDenied) {
		writeError(http.StatusForbidden, "MULTICA_FORBIDDEN", "您没有权限操作此任务的 Multica 信息")
		return
	}
	if errors.Is(err, model.ErrMissionNotFound) {
		writeError(http.StatusNotFound, "MISSION_NOT_FOUND", "任务不存在")
		return
	}
	if errors.Is(err, logic.ErrMissionInvalidInput) {
		writeError(http.StatusBadRequest, "MULTICA_MISSION_NOT_EXECUTABLE", "当前任务不可使用 Multica")
		return
	}
	if errors.Is(err, logic.ErrMulticaWorkItemForbidden) || errors.Is(err, logic.ErrPermDocumentView) {
		writeError(http.StatusForbidden, "MULTICA_FORBIDDEN", "您没有权限访问此工作项的 Multica 信息")
		return
	}
	if errors.Is(err, logic.ErrCredentialInvalid) {
		writeError(http.StatusUnprocessableEntity, "MULTICA_CREDENTIAL_INVALID", "Token 不可用")
		return
	}
	status := http.StatusBadRequest
	code := "MULTICA_REQUEST_FAILED"
	if errors.Is(err, logic.ErrCredentialMissing) {
		status = http.StatusPreconditionFailed
		code = "MULTICA_CREDENTIAL_MISSING"
	}
	if errors.Is(err, logic.ErrBindingCreating) {
		status = http.StatusConflict
		code = "MULTICA_ISSUE_CREATING"
	}
	if errors.Is(err, logic.ErrRemoteIssueAlreadyBound) {
		writeError(http.StatusConflict, "MULTICA_REMOTE_ISSUE_ALREADY_BOUND", "远端 Multica Issue 已绑定其他工作项")
		return
	}
	if upstream != nil {
		if upstream.Status == http.StatusUnauthorized {
			writeError(http.StatusUnprocessableEntity, "MULTICA_CREDENTIAL_INVALID", "Multica Token 不可用")
			return
		}
		writeError(http.StatusBadGateway, "MULTICA_REQUEST_FAILED", "Multica 服务请求失败")
		return
	}
	writeError(status, code, "Mutica request failed")
}

func GetMulticaConnectionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		out, err := s.Connection(r.Context(), multicaUserID(r))
		if err != nil {
			multicaError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, out)
	}
}
func PutMulticaCredentialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		var req multicaCredentialRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req) != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "invalid json body")
			return
		}
		out, err := s.SaveCredential(r.Context(), multicaUserID(r), req.Token)
		if err != nil {
			multicaError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, out)
	}
}
func DeleteMulticaCredentialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		if err := s.DeleteCredential(r.Context(), multicaUserID(r)); err != nil {
			multicaError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]bool{"revoked": true})
	}
}
func GetMulticaWorkspacesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		out, err := s.Workspaces(r.Context(), multicaUserID(r))
		if err != nil {
			multicaError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, out)
	}
}
func GetMulticaProjectsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		id := multicaPathID(r)
		out, err := s.Projects(r.Context(), multicaUserID(r), id)
		if err != nil {
			multicaError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, out)
	}
}
func GetMulticaAgentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		id := multicaPathID(r)
		out, err := s.Agents(r.Context(), multicaUserID(r), id)
		if err != nil {
			multicaError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, out)
	}
}
func GetMulticaBindingHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return getMulticaBindingHandler(svcCtx, (*logic.MulticaService).Binding)
}
func GetMulticaMissionBindingHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return getMulticaBindingHandler(svcCtx, (*logic.MulticaService).MissionBinding)
}
func getMulticaBindingHandler(svcCtx *svc.ServiceContext, binding func(*logic.MulticaService, context.Context, string, string) (*logic.MulticaBinding, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		id := multicaPathID(r)
		out, err := binding(s, r.Context(), multicaUserID(r), id)
		if err != nil {
			multicaError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, out)
	}
}
func PostMulticaIssueHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return postMulticaIssueHandler(svcCtx, (*logic.MulticaService).CreateIssue)
}
func PostMulticaMissionIssueHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return postMulticaIssueHandler(svcCtx, (*logic.MulticaService).CreateMissionIssue)
}
func postMulticaIssueHandler(svcCtx *svc.ServiceContext, create func(*logic.MulticaService, context.Context, string, string, logic.MulticaCreateIssueRequest) (*logic.MulticaBinding, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		id := multicaPathID(r)
		var req multicaIssueRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req) != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "invalid json body")
			return
		}
		if req.WorkspaceID == "" || req.WorkspaceSlug == "" || req.AgentID == "" {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "workspace and agent are required")
			return
		}
		out, err := create(s, r.Context(), multicaUserID(r), id, logic.MulticaCreateIssueRequest{
			WorkspaceID:      req.WorkspaceID,
			WorkspaceSlug:    req.WorkspaceSlug,
			AgentID:          req.AgentID,
			ProjectID:        req.ProjectID,
			StartImmediately: req.StartImmediately,
		})
		if err != nil {
			multicaError(w, r, err)
			return
		}
		code := http.StatusCreated
		if out.AlreadyBound {
			code = http.StatusOK
		}
		lifecyclehttp.WriteSuccess(w, r, code, out)
	}
}

func PostMulticaStatusWebhookHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := multicaService(svcCtx, w, r)
		if !ok {
			return
		}
		multicaStatusWebhookHTTPHandler(service).ServeHTTP(w, r)
	}
}

func multicaStatusWebhookHTTPHandler(service multicaStatusWebhookService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := multicaWebhookBearer(r.Header.Get("Authorization"))
		if !ok {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "MULTICA_WEBHOOK_UNAUTHORIZED", "valid bearer credential is required")
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		var req logic.MulticaStatusWebhookRequest
		if err := decoder.Decode(&req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "invalid json body")
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "body must contain exactly one json object")
			return
		}
		out, err := service.UpdateStatusFromWebhook(r.Context(), token, req)
		if err != nil {
			multicaWebhookError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, out)
	})
}

func multicaWebhookBearer(value string) (string, bool) {
	parts := strings.Fields(value)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
		return "", false
	}
	return strings.TrimSpace(parts[1]), true
}

func multicaWebhookError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, logic.ErrMulticaMCPUnauthorized):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "MULTICA_WEBHOOK_UNAUTHORIZED", "credential is invalid or has been revoked")
	case errors.Is(err, logic.ErrMulticaWebhookForbidden), errors.Is(err, logic.ErrMissionPermissionDenied):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "MULTICA_WEBHOOK_FORBIDDEN", "credential does not match issue binding")
	case errors.Is(err, logic.ErrMulticaWebhookBindingNotFound), errors.Is(err, model.ErrMissionNotFound):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "MULTICA_WEBHOOK_BINDING_NOT_FOUND", "bound Multica issue was not found")
	case errors.Is(err, logic.ErrMulticaWebhookValidation), errors.Is(err, logic.ErrMissionInvalidInput):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
	case errors.Is(err, logic.ErrMulticaDisabled):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "MULTICA_DISABLED", "Multica integration is unavailable")
	default:
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusInternalServerError, "MULTICA_WEBHOOK_FAILED", "failed to update work item status")
	}
}
