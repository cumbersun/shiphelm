/**
 * @file apps/backend/internal/handler/execution_handler.go
 * @module backend/execution-http
 * @description Execution HTTP v1 的认证消息入口和稳定错误响应，不承载 Provider 或 WebSocket 业务状态。
 * @owner Snow-Web3-BE
 */
package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type ExecutionMessageService interface {
	CreateMessageRun(context.Context, localconversation.CreateMessageRunInput) (localconversation.Message, localconversation.Run, error)
}

type GatewayRunNotifier interface {
	Notify(context.Context, string) error
}

type ExecutionHandler struct {
	workflowSC      *svc.ServiceContext
	materialsLoader taskMaterialsLoader
	service         ExecutionMessageService
	notifier        GatewayRunNotifier
	contextResolver func(*http.Request, string) localconversation.InstructionResolver
}

func NewExecutionHandler(service ExecutionMessageService, notifiers ...GatewayRunNotifier) *ExecutionHandler {
	handler := &ExecutionHandler{service: service}
	if len(notifiers) > 0 {
		handler.notifier = notifiers[0]
	}
	return handler
}

type executionMessageRequest struct {
	workflowSendVersions
	localconversation.RequestSelection
	ClientRequestID string  `json:"client_request_id"`
	Content         string  `json:"content"`
	Model           *string `json:"model"`
	WorkspaceRef    *string `json:"workspace_ref"`
}

type executionResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func (h *ExecutionHandler) PostMessage(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		writeExecutionError(r, w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if h == nil || h.service == nil {
		writeExecutionError(r, w, http.StatusServiceUnavailable, "execution_unavailable", "execution service unavailable")
		return
	}
	var input executionMessageRequest
	if err := decodeBody(r, &input); err != nil || uuid.Validate(input.ClientRequestID) != nil || (strings.TrimSpace(input.Content) == "" && len(input.Images) == 0) {
		writeExecutionError(r, w, http.StatusBadRequest, "invalid_payload", "invalid message request")
		return
	}
	if h.workflowSC != nil {
		service, valid := h.service.(executionResourceService)
		if valid {
			conversation, e := service.GetConversation(r.Context(), userID, pathvar.Vars(r)["conversation_id"])
			if e != nil {
				writeWorkflowExecutionError(r, w, e)
				return
			}
			if conversation.WorkflowStepID != nil {
				h.postWorkflowMessage(w, r, userID, conversation, input)
				return
			}
		}
	}
	prepared, ok := h.prepareContext(r, w, userID, input.Content, input.RequestSelection)
	if !ok {
		return
	}
	prepared, ok = h.prepareMaterials(r, w, userID, pathvar.Vars(r)["conversation_id"], "", prepared, input.MaterialIDs)
	if !ok {
		return
	}
	message, run, err := h.service.CreateMessageRun(r.Context(), localconversation.CreateMessageRunInput{
		RequestContext: prepared,
		ConversationID: pathvar.Vars(r)["conversation_id"], UserID: userID,
		ClientRequestID: input.ClientRequestID, Content: input.Content, Model: input.Model, WorkspaceRef: input.WorkspaceRef,
	})
	if err != nil {
		writeCLISendError(r, w, err)
		return
	}
	if h.notifier != nil && run.GatewayID != nil {
		_ = h.notifier.Notify(r.Context(), *run.GatewayID)
	}
	httpx.WriteJsonCtx(r.Context(), w, http.StatusCreated, executionResponse{Code: http.StatusCreated, Message: "success", Data: map[string]any{
		"message": message,
		"run":     run,
		"gateway": map[string]any{"online": run.GatewayID != nil, "supports_conversation_ws_v1": run.GatewayID != nil},
	}})
}

func writeGatewayExecutionError(r *http.Request, w http.ResponseWriter, err error) bool {
	code, message := "", ""
	switch {
	case errors.Is(err, localconversation.ErrCursorBetaUnsupported):
		code, message = "cursor_beta_unsupported", err.Error()
	case errors.Is(err, localconversation.ErrGatewayBindingExpired):
		code, message = "conversation_gateway_binding_expired", "此会话关联的 Gateway 绑定已失效；若在本机重新绑定，请恢复原设备关联，或新建会话。再次重绑不会自动恢复已失效的历史关联"
	case errors.Is(err, localconversation.ErrGatewayOffline):
		code, message = "gateway_offline", "此会话关联的 Gateway 当前离线，请启动对应本机服务；重新绑定后需重启 Gateway 加载凭据"
	case errors.Is(err, localconversation.ErrProviderUnavailable):
		code, message = "provider_unavailable", "Gateway 已连接，但此会话的执行工具尚不可用，请检查本机 CLI 配置并重新检测"
	default:
		return false
	}
	writeExecutionError(r, w, http.StatusConflict, code, message)
	return true
}

func writeExecutionError(r *http.Request, w http.ResponseWriter, status int, code, message string) {
	httpx.WriteJsonCtx(r.Context(), w, status, executionResponse{Code: status, Message: message, Data: map[string]any{"error_code": code}})
}

// Shared CLI send errors keep Workflow and ordinary conversations on one contract.
func writeCLISendError(r *http.Request, w http.ResponseWriter, err error) {
	if writeGatewayExecutionError(r, w, err) {
		return
	}
	switch {
	case errors.Is(err, localconversation.ErrImageBinding):
		writeExecutionError(r, w, http.StatusConflict, "image_binding_mismatch", "图片不属于此会话绑定的 Gateway，请在对应本机重新粘贴")
	case errors.Is(err, localconversation.ErrConversationNotFound):
		writeExecutionError(r, w, http.StatusNotFound, "conversation_not_found", "conversation not found")
	case errors.Is(err, localconversation.ErrConversationArchived):
		writeExecutionError(r, w, http.StatusConflict, "conversation_archived", "conversation is archived")
	case errors.Is(err, localconversation.ErrPermissionGateway):
		writeExecutionError(r, w, 409, "permission_gateway_upgrade", err.Error())
		return
	case errors.Is(err, localconversation.ErrProviderNotConnected):
		writeExecutionError(r, w, http.StatusConflict, "provider_not_connected", "尚未关联可用的执行工具，请检查 Gateway 绑定和 Codex 状态")
	case errors.Is(err, localconversation.ErrRunActive):
		writeExecutionError(r, w, http.StatusConflict, "run_active", "请等待当前执行和队列结束后修改参数")
	case errors.Is(err, localconversation.ErrProviderLocked):
		writeExecutionError(r, w, http.StatusConflict, "provider_locked", "Provider 已锁定")
	default:
		writeExecutionError(r, w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}
