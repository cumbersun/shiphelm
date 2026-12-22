package handler

import (
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
)

func CreateFeedbackBugHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request logic.FeedbackBugCreateRequest
		key, fingerprint, ok := readFeedbackWriteRequest(w, r, &request)
		if !ok {
			return
		}
		result, err := logic.CreateFeedbackBug(r.Context(), service, pathvar.Vars(r)["id"], key, fingerprint, request)
		if err != nil {
			writeFeedbackMutationError(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, result)
	}
}
