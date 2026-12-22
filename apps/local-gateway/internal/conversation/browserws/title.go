package browserws

import (
	"encoding/json"
	"net/http"
	"strings"
)

func (h *Files) conversationTitle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		localError(w, 405, "method_not_allowed")
		return
	}
	var input struct {
		Content string `json:"content"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil || strings.TrimSpace(input.Content) == "" {
		localError(w, 400, "invalid_content")
		return
	}
	if h.GenerateTitle == nil {
		localError(w, 503, "title_unavailable")
		return
	}
	if !h.generatingTitle.CompareAndSwap(false, true) {
		localError(w, 429, "title_busy")
		return
	}
	defer h.generatingTitle.Store(false)
	title, err := h.GenerateTitle(r.Context(), input.Content)
	if err != nil {
		localError(w, 503, "title_generation_failed")
		return
	}
	localReply(w, 200, map[string]string{"title": title})
}
