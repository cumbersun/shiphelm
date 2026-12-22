/**
 * @file apps/backend/internal/handler/execution_resource_handler.go
 * @module backend/execution-http
 * @description Execution HTTP v1 的 Conversation、Message、Run、Event、archive/restore/cancel 资源处理器。
 * @owner Snow-Web3-BE
 */
package handler

import (
	"context"
	"github.com/google/uuid"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type executionResourceService interface {
	ExecutionMessageService
	CreateConversation(context.Context, localconversation.CreateConversationInput) (localconversation.Conversation, error)
	ListConversations(context.Context, string, string, int, int) ([]localconversation.Conversation, error)
	GetConversation(context.Context, string, string) (localconversation.Conversation, error)
	PatchConversation(context.Context, string, string, localconversation.ConversationPatch) (localconversation.Conversation, error)
	SetConversationArchived(context.Context, string, string, bool) error
	ListMessages(context.Context, string, string, int, int) ([]localconversation.Message, error)
	ListRuns(context.Context, string, string, int, int) ([]localconversation.Run, error)
	GetRun(context.Context, string, string) (localconversation.Run, error)
	ListEvents(context.Context, string, string, int64, int) ([]localconversation.StoredEvent, error)
	CancelRun(context.Context, string, string) error
}

func (h *ExecutionHandler) resources(r *http.Request, w http.ResponseWriter) (executionResourceService, string, bool) {
	userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		writeExecutionError(r, w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return nil, "", false
	}
	service, ok := h.service.(executionResourceService)
	if !ok {
		writeExecutionError(r, w, http.StatusServiceUnavailable, "execution_unavailable", "execution service unavailable")
		return nil, "", false
	}
	return service, userID, true
}

func (h *ExecutionHandler) CreateConversation(w http.ResponseWriter, r *http.Request) {
	s, userID, ok := h.resources(r, w)
	if !ok {
		return
	}
	var req struct {
		workflowSendVersions
		WorkflowStepID *string `json:"workflow_step_id"`
		localconversation.RequestSelection
		InitialContent  *string `json:"initial_content"`
		ClientRequestID string  `json:"client_request_id"`
		Title           string  `json:"title"`
		RequirementID   *string `json:"requirement_id"`
		WorkItemID      *string `json:"work_item_id"`
		Provider        *string `json:"provider"`
		Model           *string `json:"model"`
		WorkspaceRef    *string `json:"workspace_ref"`
	}
	if decodeBody(r, &req) != nil || (req.InitialContent != nil && ((strings.TrimSpace(*req.InitialContent) == "" && len(req.Images) == 0) || uuid.Validate(req.ClientRequestID) != nil)) {
		writeExecutionError(r, w, 400, "invalid_payload", "invalid conversation request")
		return
	}
	if req.WorkflowStepID != nil {
		if h.workflowSC == nil {
			writeExecutionError(r, w, 503, "workflow_unavailable", "Workflow 执行服务不可用")
			return
		}
		h.createWorkflowConversation(w, r, userID, *req.WorkflowStepID, localconversation.CreateConversationInput{UserID: userID, InitialContent: req.InitialContent, ClientRequestID: req.ClientRequestID, Title: req.Title, RequirementID: req.RequirementID, WorkItemID: req.WorkItemID, Provider: req.Provider, Model: req.Model, WorkspaceRef: req.WorkspaceRef}, req.RequestSelection, req.workflowSendVersions)
		return
	}
	var prepared localconversation.PreparedRequestContext
	if req.InitialContent != nil {
		var valid bool
		prepared, valid = h.prepareContext(r, w, userID, *req.InitialContent, req.RequestSelection)
		if valid {
			taskID := ""
			if req.WorkItemID != nil {
				taskID = *req.WorkItemID
			}
			prepared, valid = h.prepareMaterials(r, w, userID, "", taskID, prepared, req.MaterialIDs)
		}
		if !valid {
			return
		}
	}
	row, err := s.CreateConversation(r.Context(), localconversation.CreateConversationInput{RequestContext: prepared, UserID: userID, InitialContent: req.InitialContent, ClientRequestID: req.ClientRequestID, Title: req.Title, RequirementID: req.RequirementID, WorkItemID: req.WorkItemID, Provider: req.Provider, Model: req.Model, WorkspaceRef: req.WorkspaceRef})
	if err != nil {
		if writeGatewayExecutionError(r, w, err) {
			return
		}
		if err == localconversation.ErrImageBinding {
			writeExecutionError(r, w, 409, "image_binding_mismatch", "图片不属于当前 Gateway，请重新粘贴")
			return
		}
		if err == localconversation.ErrPermissionGateway {
			writeExecutionError(r, w, 409, "permission_gateway_upgrade", err.Error())
			return
		}
		if err == localconversation.ErrProviderNotConnected {
			writeExecutionError(r, w, 409, "provider_not_connected", "Gateway 或 Codex 暂不可用，请检查后重试；草稿已保留")
			return
		}
		if err == localconversation.ErrInvalidTaskScope {
			writeExecutionError(r, w, 400, "invalid_task_scope", "任务不存在或与需求不匹配")
			return
		}
		writeExecutionError(r, w, 500, "internal_error", "internal server error")
		return
	}
	if req.InitialContent != nil && h.notifier != nil && row.GatewayID != nil {
		_ = h.notifier.Notify(r.Context(), *row.GatewayID)
	}
	httpx.WriteJsonCtx(r.Context(), w, http.StatusCreated, executionResponse{Code: 201, Message: "success", Data: row})
}

func (h *ExecutionHandler) ListConversations(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	if r.URL.Query().Get("workflow_step_id") != "" || r.URL.Query().Get("workflow_task_id") != "" {
		h.listWorkflowConversations(w, r, u)
		return
	}
	page, size := pageArgs(r, 20)
	rows, err := s.ListConversations(r.Context(), u, r.URL.Query().Get("status"), (page-1)*size, size)
	if err != nil {
		writeExecutionError(r, w, 500, "internal_error", "internal server error")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: map[string]any{"items": rows, "page": page, "page_size": size}})
}
func (h *ExecutionHandler) GetConversation(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	row, err := s.GetConversation(r.Context(), u, param(r, "conversation_id"))
	if err != nil {
		writeExecutionError(r, w, 404, "conversation_not_found", "conversation not found")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: row})
}
func (h *ExecutionHandler) PatchConversation(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	var p localconversation.ConversationPatch
	if decodeBody(r, &p) != nil {
		writeExecutionError(r, w, 400, "invalid_payload", "invalid patch")
		return
	}
	row, err := s.PatchConversation(r.Context(), u, param(r, "conversation_id"), p)
	if err != nil {
		if err == localconversation.ErrProviderLocked {
			writeExecutionError(r, w, 409, "provider_locked", "Provider 已锁定，请新建会话")
			return
		}
		if err == localconversation.ErrRunActive {
			writeExecutionError(r, w, 409, "run_active", "请等待当前执行和队列结束后修改参数")
			return
		}
		writeExecutionError(r, w, 404, "conversation_not_found", "conversation not found")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: row})
}
func (h *ExecutionHandler) SetArchived(archived bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, u, ok := h.resources(r, w)
		if !ok {
			return
		}
		row, err := s.GetConversation(r.Context(), u, param(r, "conversation_id"))
		if err != nil {
			writeExecutionError(r, w, 404, "conversation_not_found", "会话不存在")
			return
		}
		if row.WorkflowStepID != nil {
			h.archiveWorkflowConversation(w, r, row, archived)
			return
		}
		if err := s.SetConversationArchived(r.Context(), u, param(r, "conversation_id"), archived); err != nil {
			code := "conversation_not_found"
			status := 404
			if err == localconversation.ErrConversationHasActiveRun {
				code = "conversation_has_active_run"
				status = 409
			}
			writeExecutionError(r, w, status, code, err.Error())
			return
		}
		httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: map[string]bool{"archived": archived}})
	}
}
func (h *ExecutionHandler) ListMessages(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	p, n := pageArgs(r, 100)
	rows, err := s.ListMessages(r.Context(), u, param(r, "conversation_id"), (p-1)*n, n)
	if err != nil {
		writeExecutionError(r, w, 500, "internal_error", "internal server error")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: map[string]any{"items": rows}})
}
func (h *ExecutionHandler) ListRuns(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	p, n := pageArgs(r, 50)
	rows, err := s.ListRuns(r.Context(), u, param(r, "conversation_id"), (p-1)*n, n)
	if err != nil {
		writeExecutionError(r, w, 500, "internal_error", "internal server error")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: map[string]any{"items": rows}})
}
func (h *ExecutionHandler) GetRun(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	var row localconversation.Run
	var err error
	if summary, ok := s.(interface {
		GetRunSummary(context.Context, string, string) (localconversation.Run, error)
	}); ok {
		row, err = summary.GetRunSummary(r.Context(), u, param(r, "run_id"))
	} else {
		row, err = s.GetRun(r.Context(), u, param(r, "run_id"))
	}
	if err != nil {
		writeExecutionError(r, w, 404, "run_not_found", "run not found")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: row})
}
func (h *ExecutionHandler) ListEvents(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after_seq"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rows, err := s.ListEvents(r.Context(), u, param(r, "run_id"), after, limit)
	if err != nil {
		writeExecutionError(r, w, 500, "internal_error", "internal server error")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: map[string]any{"items": rows}})
}
func (h *ExecutionHandler) CancelRun(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	if err := s.CancelRun(r.Context(), u, param(r, "run_id")); err != nil {
		writeExecutionError(r, w, 409, "run_not_cancellable", "消息已开始执行或已被取消，请刷新队列后重试")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: map[string]string{"status": "cancelled"}})
}

func param(r *http.Request, key string) string { return pathvar.Vars(r)[key] }
func pageArgs(r *http.Request, defaultSize int) (int, int) {
	p, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if p < 1 {
		p = 1
	}
	s, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if s < 1 {
		s = defaultSize
	}
	return p, s
}
