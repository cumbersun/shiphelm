package handler

import (
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
)

func PreviewAgentIterationCalendarHandler(service *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.IterationCalendarPreviewRequest
		if e := decodeAgentMCPJSON(r, &req); e != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, e := logic.NewAgentMCPLogic(r.Context(), service).PreviewAgentIterations(&req)
		if e != nil {
			writeAgentMCPError(w, r, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
func SaveAgentIterationHandler(service *svc.ServiceContext) http.HandlerFunc {
	return saveAgentIterationHandler(service, false)
}
func SaveAgentIterationCalendarHandler(service *svc.ServiceContext) http.HandlerFunc {
	return saveAgentIterationHandler(service, true)
}
func saveAgentIterationHandler(service *svc.ServiceContext, calendarOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			ID string `path:"id,optional"`
		}
		if e := httpx.ParsePath(r, &p); e != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		var req types.AgentWriteRequest
		if e := decodeAgentMCPJSON(r, &req); e != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, e := logic.NewAgentMCPLogic(r.Context(), service).SaveAgentIteration(p.ID, &req, calendarOnly)
		if e != nil {
			writeAgentMCPWriteError(w, r, service, req.MCPContext, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
func AgentNodeActionHandler(service *svc.ServiceContext, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			ID     string `path:"id"`
			NodeID string `path:"nodeId"`
		}
		if e := httpx.ParsePath(r, &p); e != nil || p.ID == "" || p.NodeID == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		var req types.AgentWriteRequest
		if e := decodeAgentMCPJSON(r, &req); e != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, e := logic.NewAgentMCPLogic(r.Context(), service).WriteAgentNodeAction(p.ID, p.NodeID, operation, &req)
		if e != nil {
			writeAgentMCPWriteError(w, r, service, req.MCPContext, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
