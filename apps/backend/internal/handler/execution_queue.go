package handler

import (
	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
	"strings"
)

func (h *ExecutionHandler) Queue(w http.ResponseWriter, r *http.Request) {
	s, user, ok := h.resources(r, w)
	if !ok {
		return
	}
	queue, ok := h.service.(localconversation.QueueRepository)
	if !ok {
		writeExecutionError(r, w, 503, "queue_unavailable", "队列服务不可用")
		return
	}
	id := param(r, "conversation_id")
	if r.Method == http.MethodPatch {
		var input struct {
			Paused *bool `json:"paused"`
		}
		if decodeBody(r, &input) != nil || input.Paused == nil {
			writeExecutionError(r, w, 400, "invalid_payload", "请选择暂停或继续")
			return
		}
		row, err := queue.SetQueuePaused(r.Context(), user, id, *input.Paused)
		if err != nil {
			writeExecutionError(r, w, 409, "queue_unavailable", "会话不可用，无法修改队列")
			return
		}
		if !*input.Paused && h.notifier != nil && row.GatewayID != nil {
			_ = h.notifier.Notify(r.Context(), *row.GatewayID)
		}
	}
	row, err := s.GetConversation(r.Context(), user, id)
	if err != nil {
		writeExecutionError(r, w, 404, "not_found", "会话不存在")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 0, Message: "success", Data: map[string]any{"paused": row.QueuePaused}})
}

func (h *ExecutionHandler) EditQueuedRun(w http.ResponseWriter, r *http.Request) {
	s, user, ok := h.resources(r, w)
	if !ok {
		return
	}
	queue, ok := h.service.(localconversation.QueueRepository)
	if !ok {
		writeExecutionError(r, w, 503, "queue_unavailable", "队列服务不可用")
		return
	}
	var input struct {
		workflowSendVersions
		localconversation.RequestSelection
		Content      string `json:"content"`
		StateVersion int64  `json:"state_version"`
	}
	if decodeBody(r, &input) != nil || input.StateVersion < 1 || (strings.TrimSpace(input.Content) == "" && len(input.Images) == 0) {
		writeExecutionError(r, w, 400, "invalid_payload", "请输入消息内容")
		return
	}
	run, err := s.GetRun(r.Context(), user, param(r, "run_id"))
	if err != nil {
		writeExecutionError(r, w, 404, "not_found", "消息不存在")
		return
	}
	if run.Status != localconversation.RunQueued || run.StateVersion != input.StateVersion {
		writeExecutionError(r, w, 409, "queue_conflict", "消息已开始执行、已取消或已被修改。编辑内容已保留，请核对后再操作。")
		return
	}
	if run.WorkflowInputRevision != nil && h.workflowSC != nil {
		h.editWorkflowRun(w, r, user, run, input.StateVersion, input.Content, input.RequestSelection, input.workflowSendVersions)
		return
	}
	prepared, ok := h.prepareContext(r, w, user, input.Content, input.RequestSelection)
	if !ok {
		return
	}
	prepared, ok = h.prepareMaterials(r, w, user, run.ConversationID, "", prepared, input.MaterialIDs)
	if !ok {
		return
	}
	if err = queue.EditQueuedRun(r.Context(), user, run.ID, input.StateVersion, input.Content, prepared); err != nil {
		if writeGatewayExecutionError(r, w, err) {
			return
		}
		if err == localconversation.ErrPermissionGateway {
			writeExecutionError(r, w, 409, "permission_gateway_upgrade", err.Error())
			return
		}
		writeExecutionError(r, w, 409, "queue_conflict", "消息已开始执行、已取消或已被修改。编辑内容已保留，请核对后再操作。")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 0, Message: "success", Data: map[string]any{"saved": true}})
}
