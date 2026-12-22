package handler

import (
	"errors"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
)

func AcceptanceTestBenchHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Vary", "Cookie, Authorization")
		if s == nil {
			http.NotFound(w, r)
			return
		}
		service, _ := acceptanceManagementService(s, w, r, false)
		if err := service.RequireAcceptanceTestBench(); err != nil {
			writeMissionError(r, w, err)
			return
		}
		var data any
		var err error
		if r.Method == http.MethodGet {
			if r.URL.Query().Get("kind") == "settings" {
				data, err = service.AcceptanceTestBenchSettings()
			} else {
				data, err = service.AcceptanceTestBenchPage(r.URL.Query().Get("kind"), r.URL.Query().Get("runId"), r.URL.Query().Get("cursor"), r.URL.Query().Get("state"))
			}
		} else if r.Method == http.MethodPost {
			var input logic.AcceptanceTestBenchAction
			if decodeJSONBody(r, &input) != nil {
				writeMissionError(r, w, productacceptance.ErrInvalidInput)
				return
			}
			data, err = service.AcceptanceTestBenchAction(input)
		} else {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err != nil {
			if errors.Is(err, productacceptance.ErrLeaseLost) {
				writeLifecycleCause(r, w, http.StatusConflict, productacceptance.ErrConflict)
				return
			}
			writeMissionError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}

func GetAcceptanceTestBenchHandler(s *svc.ServiceContext) http.HandlerFunc {
	return AcceptanceTestBenchHandler(s)
}
func RunAcceptanceTestBenchHandler(s *svc.ServiceContext) http.HandlerFunc {
	return AcceptanceTestBenchHandler(s)
}
