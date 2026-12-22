package handler

import (
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
)

func GetAgentFeedbackHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), service).GetAgentFeedback(path.ID)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
func SearchAgentFeedbacksHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request logic.AgentFeedbackListRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), service).ListAgentFeedbacks(&request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
func QueryAgentReleasesHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request logic.AgentReleaseQueryRequest
		if err := decodeAgentMCPJSON(r, &request); err != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), service).QueryAgentReleases(&request)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
