package middleware

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

const nimbusUserKeyHeader = "X-User-Key"

type nimbusUserByKey interface {
	FindOneByUserKeyFold(ctx context.Context, userKey string) (*model.Users, error)
}

func NewNimbusServiceAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return nimbusServiceAuth(svcCtx)
}

func NewNimbusQueryAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	var users nimbusUserByKey
	if svcCtx != nil {
		users = svcCtx.UsersModel
	}
	return nimbusQueryAuth(svcCtx, users)
}

func nimbusServiceAuth(svcCtx *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !nimbusInboundReady(svcCtx) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable,
					"NIMBUS_INTEGRATION_DISABLED", "Nimbus integration is disabled")
				return
			}
			if !nimbusAuthenticateBearer(svcCtx.Config.NimbusIntegration.Inbound.Token, r.Header.Get("Authorization")) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized,
					"NIMBUS_UNAUTHORIZED", "invalid Nimbus service token")
				return
			}
			next(w, r)
		}
	}
}

func nimbusQueryAuth(svcCtx *svc.ServiceContext, users nimbusUserByKey) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return nimbusServiceAuth(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
			userKey := repo.UserKeyFromSSOUsername(r.Header.Get(nimbusUserKeyHeader))
			if userKey == "" {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized,
					"NIMBUS_UNAUTHORIZED", "X-User-Key is required")
				return
			}
			if users == nil {
				lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "users model not configured")
				return
			}
			row, err := users.FindOneByUserKeyFold(r.Context(), userKey)
			if err != nil || row == nil || strings.TrimSpace(row.Id) == "" {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized,
					"NIMBUS_UNAUTHORIZED", "X-User-Key is invalid")
				return
			}
			ctx := r.Context()
			ctx = context.WithValue(ctx, ctxkey.UserIDKey, row.Id)
			ctx = context.WithValue(ctx, ctxkey.SsoUsernameKey, row.UserKey)
			if spoofed, _ := checkIdentitySpoof(r, row.Id); spoofed {
				lifecyclehttp.WriteError(w, r.WithContext(ctx), http.StatusForbidden, ErrIdentitySpoof.Error())
				return
			}
			next(w, r.WithContext(ctx))
		})
	}
}

func nimbusInboundReady(svcCtx *svc.ServiceContext) bool {
	return svcCtx != nil && svcCtx.Config.NimbusIntegration.Enabled &&
		strings.TrimSpace(svcCtx.Config.NimbusIntegration.Inbound.Token) != ""
}

func nimbusAuthenticateBearer(expected, authorization string) bool {
	const prefix = "Bearer "
	expected = strings.TrimSpace(expected)
	if expected == "" || !strings.HasPrefix(authorization, prefix) {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(authorization, prefix))
	if token == "" {
		return false
	}
	want := sha256.Sum256([]byte(expected))
	got := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(want[:], got[:]) == 1
}
