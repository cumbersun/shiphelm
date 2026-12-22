package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type executionTitleStore interface {
	SetGeneratedTitle(context.Context, string, string, int64, string) error
}

// The local Codex generates the suggestion. Backend owns title persistence and
// the compare-and-swap protecting manual renames and duplicate responses.
func (h *ExecutionHandler) SaveGeneratedTitle(w http.ResponseWriter, r *http.Request) {
	s, user, ok := h.resources(r, w)
	if !ok {
		return
	}
	var input struct {
		Title        string `json:"title"`
		StateVersion int64  `json:"state_version"`
	}
	if decodeBody(r, &input) != nil || input.StateVersion != 1 || !validExecutionTitle(input.Title) {
		writeExecutionError(r, w, 400, "invalid_title", "invalid generated title")
		return
	}
	id := param(r, "conversation_id")
	if _, err := s.GetConversation(r.Context(), user, id); err != nil {
		writeExecutionError(r, w, 404, "conversation_not_found", "conversation not found")
		return
	}
	store, ok := h.service.(executionTitleStore)
	if !ok {
		writeExecutionError(r, w, 503, "title_unavailable", "title persistence unavailable")
		return
	}
	if err := store.SetGeneratedTitle(r.Context(), user, id, input.StateVersion, strings.TrimSpace(input.Title)); err != nil {
		writeExecutionError(r, w, 500, "internal_error", "unable to save title")
		return
	}
	row, err := s.GetConversation(r.Context(), user, id)
	if err != nil {
		writeExecutionError(r, w, 404, "conversation_not_found", "conversation not found")
		return
	}
	httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: row})
}
func validExecutionTitle(title string) bool {
	v := strings.TrimSpace(title)
	return v != "" && v != "新会话" && len([]rune(v)) <= 32 && !strings.ContainsAny(v, "\n\r`")
}
