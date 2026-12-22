package handler

import (
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
)

func caseAgentScoped(service *svc.ServiceContext, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cerr := logic.CaseAgentManagementContext(r.Context(), service)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		next(w, r.WithContext(ctx))
	}
}

func caseAgentCommand(service *svc.ServiceContext, tool string) http.HandlerFunc {
	return caseAgentScoped(service, func(w http.ResponseWriter, r *http.Request) {
		var cmd logic.CaseAgentCommand
		if err := decodeAgentMCPJSON(r, &cmd); err != nil {
			writeAgentMCPError(w, r, logic.ErrAgentValidation)
			return
		}
		vars := pathvar.Vars(r)
		result, cerr := logic.RunCaseAgentCommand(r.Context(), service, tool, vars["id"], vars["userId"], cmd)
		if cerr != nil {
			writeCaseError(w, r, cerr)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	})
}
