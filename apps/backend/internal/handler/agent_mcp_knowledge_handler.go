package handler

import (
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
)

func PreviewAgentKnowledgeMaterialHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req logic.AgentMaterialPreviewRequest
		if decodeAgentMCPJSON(r, &req) != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, e := logic.NewAgentMCPLogic(r.Context(), service).PreviewAgentKnowledgeMaterials(&req)
		if e != nil {
			writeAgentMCPError(w, r, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
func SaveAgentKnowledgeMaterialHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			WikiID string `path:"wikiId"`
		}
		if httpx.ParsePath(r, &p) != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		var req types.AgentWriteRequest
		if decodeAgentMCPJSON(r, &req) != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, e := logic.NewAgentMCPLogic(r.Context(), service).SaveAgentKnowledgeMaterials(p.WikiID, &req)
		if e != nil {
			writeAgentMCPWriteError(w, r, service, req.MCPContext, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
