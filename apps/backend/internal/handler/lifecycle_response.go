package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"

	"github.com/zeromicro/go-zero/core/logx"
)

func writeLifecycleSuccess(r *http.Request, w http.ResponseWriter, status int, data any) {
	lifecyclehttp.WriteSuccess(w, r, status, data)
}

func writeLifecycleError(r *http.Request, w http.ResponseWriter, status int, message string) {
	if message == logic.ErrRequirementCompleted.Error() || message == logic.ErrRequirementTerminated.Error() {
		status = http.StatusConflict
	}
	lifecyclehttp.WriteError(w, r, status, message)
}

func writeLifecycleCause(r *http.Request, w http.ResponseWriter, status int, err error) {
	if lifecyclehttp.IsDatabaseError(err) {
		if r != nil {
			logx.WithContext(r.Context()).Errorf("database error hidden from client: %v", err)
		}
		writeLifecycleError(r, w, http.StatusInternalServerError, "internal server error")
		return
	}
	message := ""
	if err != nil {
		message = err.Error()
	}
	writeLifecycleError(r, w, status, message)
}

func writeLifecycleInternalError(r *http.Request, w http.ResponseWriter, err error) {
	if err != nil {
		logx.WithContext(r.Context()).Errorf("request failed: %v", err)
	}
	writeLifecycleError(r, w, http.StatusInternalServerError, "internal server error")
}

func writeLifecycleErrorWithData(r *http.Request, w http.ResponseWriter, status int, message string, data any) {
	lifecyclehttp.WriteErrorWithData(w, r, status, message, data)
}

func writeLifecycleErrorWithCode(r *http.Request, w http.ResponseWriter, status int, code, message string) {
	lifecyclehttp.WriteErrorWithStringCode(w, r, status, code, message)
}

// WriteLifecycleError exposes the lifecycle error envelope for handlers.
func WriteLifecycleError(w http.ResponseWriter, r *http.Request, status int, message string) {
	writeLifecycleError(r, w, status, message)
}

// WriteLifecycleUserNotFound writes 401 with code USER_NOT_FOUND (platform user missing after auth).
func WriteLifecycleUserNotFound(w http.ResponseWriter, r *http.Request) {
	lifecyclehttp.WriteUnauthorizedUserNotFound(w, r)
}
