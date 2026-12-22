package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
)

func SaveAgentMissionResultHandler(s *svc.ServiceContext) http.HandlerFunc {
	return agentMissionActHandler(s, true)
}
func ActAgentMissionHandler(s *svc.ServiceContext) http.HandlerFunc {
	return agentMissionActHandler(s, false)
}
func agentMissionActHandler(s *svc.ServiceContext, resultOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || !isNonNilUUID(path.ID) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, 400, "VALIDATION_FAILED", "Mission UUID required")
			return
		}
		var req types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, 400, "VALIDATION_FAILED", "invalid action envelope")
			return
		}
		// Each private route inherits precisely the corresponding Web permission.
		// A result permission cannot be reused for task lifecycle/assignment actions.
		var kind struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal(req.Arguments, &kind); err != nil || (kind.Action == "save_result") != resultOnly {
			lifecyclehttp.WriteErrorWithStringCode(w, r, 400, "VALIDATION_FAILED", "action does not match this route")
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), s).ActOnMission(path.ID, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, s, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
