package handler

import (
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/workbenchonboarding"
	"net/http"
	"strings"
)

func WorkbenchOnboardingHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		uid, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if strings.TrimSpace(uid) == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusServiceUnavailable, "storage unavailable")
			return
		}
		store := workbenchonboarding.Store{DB: svcCtx.DefaultDB}
		state := workbenchonboarding.State{Version: workbenchonboarding.Version}
		var err error
		if r.Method == http.MethodGet {
			state, err = store.Get(r.Context(), uid)
		} else {
			err = store.Complete(r.Context(), uid)
			state.Completed = err == nil
		}
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, state)
	}
}
