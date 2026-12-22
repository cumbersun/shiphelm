package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func SaveFeedbackDraftHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request logic.FeedbackDraftRequest
		key, fingerprint, ok := readFeedbackWriteRequest(w, r, &request)
		if !ok {
			return
		}
		result, err := logic.SaveFeedbackDraft(r.Context(), service, pathvar.Vars(r)["id"], key, fingerprint, request)
		if err != nil {
			writeFeedbackMutationError(w, r, err)
			return
		}
		writeLifecycleSuccess(r, w, 200, result)
	}
}
