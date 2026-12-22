package middleware

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/transflow"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
)

// NewTransflowCallbackAuthMiddleware is intentionally independent from SSO.
// It protects only the Transflow integration routes explicitly registered with it.
func NewTransflowCallbackAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if svcCtx == nil || !svcCtx.Conf().TransflowIntegration.Enabled {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable,
					"TRANSFLOW_INTEGRATION_DISABLED", "Transflow integration is disabled")
				return
			}
			tokens := transflow.NewTokenSet(svcCtx.Conf().TransflowIntegration.Inbound.Tokens)
			if !tokens.Authenticate(r.Header.Get("Authorization")) {
				metrics.IncTransflowCallbackAuthFailure("invalid_token")
				logx.WithContext(r.Context()).Errorf("transflow callback authentication failed path=%s", r.URL.Path)
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized,
					"TRANSFLOW_UNAUTHORIZED", "invalid Transflow callback token")
				return
			}
			next(w, r)
		}
	}
}
