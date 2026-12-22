package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/feedback"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/types"
)

func prepareFeedbackRequirementCreate(w http.ResponseWriter, r *http.Request, req *types.LifecycleCreateRequirementRequest, body []byte) bool {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(body, &fields) // The existing decoder already checked JSON.
	present := false
	for field := range fields {
		present = present || strings.EqualFold(field, "feedbackId")
	}
	if !present {
		return false
	}
	if actor, err := logic.GetUserIDFromCtx(r.Context()); err != nil || actor == "" {
		writeErrorCode(r, w, 401, "UNAUTHORIZED", "authentication required")
		return true
	}
	key, err := feedback.IdempotencyKey(r.Header.Get("Idempotency-Key"), r.Header.Get("X-Operation-Id"))
	if err != nil {
		writeErrorCode(r, w, 400, "INVALID_REQUEST", "stable operation key required")
		return true
	}
	fingerprint, err := feedback.RequestFingerprint(r.Method, r.URL.EscapedPath(), body)
	if err != nil || strings.TrimSpace(req.FeedbackID) == "" {
		writeErrorCode(r, w, 400, "INVALID_REQUEST", "invalid feedback requirement request")
		return true
	}
	*r = *r.WithContext(logic.WithFeedbackRequirementOperation(r.Context(), key, fingerprint))
	return false
}
