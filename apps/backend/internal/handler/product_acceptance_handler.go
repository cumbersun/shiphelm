package handler

import (
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
)

func acceptanceMissionID(w http.ResponseWriter, r *http.Request) (string, bool) {
	var path missionPath
	if err := httpx.ParsePath(r, &path); err != nil || !isNonNilUUID(path.ID) {
		writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id")
		return "", false
	}
	return path.ID, true
}
func GetMissionAcceptanceHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := acceptanceMissionID(w, r)
		if !ok {
			return
		}
		data, err := logic.NewMissionService(r.Context(), s).Acceptance(id)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
func SaveMissionAcceptanceResultHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := acceptanceMissionID(w, r)
		if !ok {
			return
		}
		var req types.SaveMissionAcceptanceResultRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		data, err := logic.NewMissionService(r.Context(), s).SaveAcceptanceResult(id, req)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
func ListMissionAcceptanceHistoryHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := acceptanceMissionID(w, r)
		if !ok {
			return
		}
		data, err := logic.NewMissionService(r.Context(), s).AcceptanceHistory(id)
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
