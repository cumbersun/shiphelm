package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"gateai_aicp/apps/backend/internal/feedback"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func readFeedbackWriteRequest(w http.ResponseWriter, r *http.Request, request any) (string, string, bool) {
	if actor, err := logic.GetUserIDFromCtx(r.Context()); err != nil || actor == "" {
		writeErrorCode(r, w, 401, "UNAUTHORIZED", "authentication required")
		return "", "", false
	}
	key, err := feedback.IdempotencyKey(r.Header.Get("Idempotency-Key"), r.Header.Get("X-Operation-Id"))
	if err != nil {
		writeFeedbackMutationError(w, r, err)
		return "", "", false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		writeErrorCode(r, w, 400, "INVALID_REQUEST", "invalid feedback body")
		return "", "", false
	}
	fingerprint, err := feedback.RequestFingerprint(r.Method, r.URL.EscapedPath(), body)
	if err != nil {
		writeErrorCode(r, w, 400, "INVALID_REQUEST", "invalid feedback body")
		return "", "", false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(request); err != nil {
		writeErrorCode(r, w, 400, "INVALID_REQUEST", "invalid feedback fields")
		return "", "", false
	}
	return key, fingerprint, true
}

func ChangeFeedbackLinkHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request logic.FeedbackLinkRequest
		key, fingerprint, ok := readFeedbackWriteRequest(w, r, &request)
		if !ok {
			return
		}
		vars := pathvar.Vars(r)
		result, err := logic.ChangeFeedbackLink(r.Context(), service, vars["id"], vars["linkId"], key, fingerprint, request)
		if err != nil {
			writeFeedbackMutationError(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, result)
	}
}
