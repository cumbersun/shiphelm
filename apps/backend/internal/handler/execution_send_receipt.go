package handler

import (
	"context"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
)

func (h *ExecutionHandler) SendReceipt(w http.ResponseWriter, r *http.Request) {
	_, user, ok := h.resources(r, w)
	if !ok {
		return
	}
	key := pathvar.Vars(r)["client_request_id"]
	if uuid.Validate(key) != nil {
		writeExecutionError(r, w, 400, "invalid_request_id", "invalid request ID")
		return
	}
	lookup, ok := h.service.(interface {
		FindSendReceipt(context.Context, string, string) (*lc.Conversation, error)
	})
	if !ok {
		writeExecutionError(r, w, 503, "execution_unavailable", "receipt lookup unavailable")
		return
	}
	row, err := lookup.FindSendReceipt(r.Context(), user, key)
	if err != nil {
		writeExecutionError(r, w, 500, "receipt_unavailable", "暂时无法确认发送结果，请稍后重试")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: map[string]any{"conversation": row}})
}
