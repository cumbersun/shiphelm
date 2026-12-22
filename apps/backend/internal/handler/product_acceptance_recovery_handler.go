package handler

import (
	"errors"
	"net/http"

	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
)

func ListRecoverableAcceptanceRunsHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, _ := acceptanceManagementService(s, w, r, false)
		data, err := service.RecoverableAcceptanceRuns(r.URL.Query().Get("cursor"))
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}

func ResumeAcceptanceRunHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, _ := acceptanceManagementService(s, w, r, false)
		var input struct {
			RunID string `json:"runId"`
		}
		if err := decodeJSONBody(r, &input); err != nil {
			writeMissionError(r, w, productacceptance.ErrInvalidInput)
			return
		}
		data, err := service.ResumeAcceptanceRun(input.RunID)
		if errors.Is(err, productacceptance.ErrLeaseLost) {
			writeLifecycleCause(r, w, http.StatusConflict, productacceptance.ErrConflict)
			return
		}
		if err != nil {
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}
