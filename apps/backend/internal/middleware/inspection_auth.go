package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/svc"
)

// Inspection credentials establish user identity only. Downstream authorization is unchanged.
func authenticateInspectionToken(w http.ResponseWriter, r *http.Request, next http.HandlerFunc, s *svc.ServiceContext, token string) {
	if s == nil || !s.Conf().InspectionAuth.Enabled || !inspectionauth.ValidToken(token) {
		lifecyclehttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	if s.InspectionCredentials == nil {
		lifecyclehttp.WriteError(w, r, http.StatusServiceUnavailable, "authentication unavailable")
		return
	}
	credential, err := s.InspectionCredentials.Authenticate(r.Context(), token)
	if errors.Is(err, inspectionauth.ErrUnauthorized) {
		lifecyclehttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err != nil {
		lifecyclehttp.WriteError(w, r, http.StatusServiceUnavailable, "authentication unavailable")
		return
	}

	if s.UsersModel == nil {
		lifecyclehttp.WriteError(w, r, http.StatusServiceUnavailable, "authentication unavailable")
		return
	}
	user, err := s.UsersModel.FindOne(r.Context(), credential.UserID)
	if err != nil && !model.IsNotFound(err) {
		lifecyclehttp.WriteError(w, r, http.StatusServiceUnavailable, "authentication unavailable")
		return
	}
	if err != nil || user == nil || user.DeletedAt.Valid || user.Status != "ACTIVE" {
		lifecyclehttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	if spoofed, _ := checkIdentitySpoof(r, user.Id); spoofed {
		lifecyclehttp.WriteError(w, r, http.StatusForbidden, ErrIdentitySpoof.Error())
		return
	}
	username := strings.TrimSpace(user.Username)
	if username == "" {
		username = user.UserKey
	}
	ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user.Id)
	ctx = context.WithValue(ctx, ctxkey.SsoUsernameKey, username)
	ctx = context.WithValue(ctx, ctxkey.InspectionCredentialIDKey, credential.ID)
	next(w, r.WithContext(ctx))
}
