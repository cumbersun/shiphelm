package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func GetAgentMissionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		data, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).GetMission(path.ID, strings.Split(r.URL.Query().Get("include_sections"), ",")...)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, data)
	}
}

func WriteAgentMissionHandler(svcCtx *svc.ServiceContext, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if operation != "create" {
			if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
				writeAgentMCPError(w, r, logic.ErrAgentValidation)
				return
			}
		}
		var req types.AgentWriteRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).WriteMission(operation, path.ID, &req)
		if err != nil {
			writeAgentMCPWriteError(w, r, svcCtx, req.MCPContext, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func SearchAgentMissionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req logic.AgentMissionListRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		data, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).SearchMissions(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, data)
	}
}

func QueryAgentWorkloadHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req logic.AgentWorkloadRequest
		if err := decodeAgentMCPJSON(r, &req); err != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		result, err := logic.NewAgentMCPLogic(r.Context(), svcCtx).QueryWorkload(&req)
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
