package handler

import (
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
)

func WriteAgentFeedbackHandler(service *svc.ServiceContext, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			ID     string `path:"id,optional"`
			LinkID string `path:"linkId,optional"`
		}
		if e := httpx.ParsePath(r, &p); e != nil || operation != "create" && p.ID == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		var request types.AgentWriteRequest
		if e := decodeAgentMCPJSON(r, &request); e != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, e := logic.NewAgentMCPLogic(r.Context(), service).WriteAgentFeedback(p.ID, operation, &request, p.LinkID)
		if e != nil {
			writeAgentMCPWriteError(w, r, service, request.MCPContext, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
