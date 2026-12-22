package handler

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
	"strconv"
)

type executionHistoryService interface {
	History(context.Context, string, string, string, int) (localconversation.HistoryPage, error)
	SyncHistory(context.Context, string, string, string, []localconversation.RunRevision) (localconversation.HistoryPage, error)
}

func (h *ExecutionHandler) History(w http.ResponseWriter, r *http.Request) {
	s, u, ok := h.resources(r, w)
	if !ok {
		return
	}
	history, ok := s.(executionHistoryService)
	if !ok {
		writeExecutionError(r, w, 503, "execution_unavailable", "execution history unavailable")
		return
	}
	var page localconversation.HistoryPage
	var err error
	if r.Method == http.MethodPost {
		var req struct {
			After string                          `json:"after"`
			Known []localconversation.RunRevision `json:"known"`
		}
		if decodeBody(r, &req) != nil {
			writeExecutionError(r, w, 400, "invalid_payload", "invalid sync request")
			return
		}
		page, err = history.SyncHistory(r.Context(), u, param(r, "conversation_id"), req.After, req.Known)
	} else {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		page, err = history.History(r.Context(), u, param(r, "conversation_id"), r.URL.Query().Get("before"), limit)
	}
	if err != nil {
		status := 500
		code := "history_unavailable"
		if errors.Is(err, localconversation.ErrHistoryCursor) {
			status = 400
			code = "invalid_cursor"
		}
		if errors.Is(err, localconversation.ErrConversationNotFound) {
			status = 404
			code = "conversation_not_found"
		}
		writeExecutionError(r, w, status, code, "history request failed")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: page})
}
