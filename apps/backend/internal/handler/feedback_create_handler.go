package handler

import (
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
)

func CreateFeedbackHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request logic.FeedbackCreateRequest
		key, fingerprint, ok := readFeedbackWriteRequest(w, r, &request)
		if !ok {
			return
		}
		result, err := logic.CreateFeedback(logic.WithFeedbackNotificationOrigin(r.Context(), r.Header.Get("Origin")), service, key, fingerprint, request)
		if err != nil {
			writeFeedbackMutationError(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, 201, result)
	}
}
