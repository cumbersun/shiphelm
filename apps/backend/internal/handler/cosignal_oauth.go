// Registers Cosignal's opt-in browser authorization provider.
// @owner Codrive
package handler

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/servicesign"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/cosignalauth"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest"
)

func cosignalOAuthHTTP(sc *svc.ServiceContext) *cosignalauth.HTTP {
	issuer := strings.TrimRight(sc.Config.Cosignal.OAuthIssuer, "/")
	if issuer == "" || sc.DefaultDB == nil {
		return nil
	}
	// This must be an explicitly configured browser origin, never a request Host.
	origin, err := url.Parse(issuer)
	if err != nil || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || origin.Path != "" {
		panic("invalid Cosignal.OAuthIssuer")
	}
	if origin.Scheme != "https" && !(origin.Scheme == "http" && (origin.Hostname() == "localhost" || origin.Hostname() == "127.0.0.1")) {
		panic("Cosignal.OAuthIssuer requires HTTPS")
	}
	h := cosignalauth.HTTP{Service: cosignalauth.New(sc.DefaultDB, cosignalauth.Client{ID: "cosignal", Name: "Cosignal", Issuer: issuer, RedirectURI: "http://127.0.0.1:43189/oauth/callback"}), UserID: func(r *http.Request) string { uid, _ := r.Context().Value(ctxkey.UserIDKey).(string); return uid }}
	ttl, err := sc.Config.Cosignal.SessionTTLSeconds()
	if err != nil {
		panic(err)
	}
	h.Service.SessionTTLSeconds = ttl
	return &h
}
func registerCosignalOAuth(server *rest.Server, sc *svc.ServiceContext, auth rest.Middleware) {
	h := cosignalOAuthHTTP(sc)
	if h == nil {
		return
	}

	server.AddRoutes(rest.WithMiddleware(auth,
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/competitive-research/app-config", Handler: CosignalAppConfigHandler(sc.Config.Cosignal)},
		rest.Route{Method: http.MethodGet, Path: "/api/oauth/authorize", Handler: h.Authorize},
		rest.Route{Method: http.MethodPost, Path: "/api/oauth/consent", Handler: h.Consent},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/research-launches", Handler: WorkflowExecutionHandler(sc, "research-launch")},
		rest.Route{Method: http.MethodGet, Path: "/api/workflow-instances/:id/steps/:stepId/research-launches/:launchId", Handler: WorkflowExecutionHandler(sc, "research-launch-status")},
	))
}
func registerCosignalInner(server *rest.Server, sc *svc.ServiceContext) {
	h := cosignalOAuthHTTP(sc)
	if h == nil {
		return
	}
	secret, err := servicesign.ParseSecret(sc.Config.Cosignal.ServiceSecret)
	if err != nil {
		panic(err)
	}
	verifier := servicesign.Verifier{Secret: secret, Claim: func(ctx context.Context, key string, ttl time.Duration) (bool, error) {
		if sc.Redis == nil {
			return false, fmt.Errorf("signature replay store unavailable")
		}
		return sc.Redis.SetnxExCtx(ctx, key, "1", int(ttl/time.Second))
	}}
	routes := []rest.Route{
		{Method: http.MethodGet, Path: "/internal/v1/cosignal/integrations/competitive-research/targets", Handler: cosignalDelegated(h.Service, cosignalTargets(sc))},
		{Method: http.MethodPost, Path: "/internal/v1/cosignal/integrations/competitive-research/targets/resolve", Handler: cosignalDelegated(h.Service, cosignalTargets(sc))},

		{Method: http.MethodGet, Path: "/internal/v1/cosignal/integrations/competitive-research/gateway-status", Handler: cosignalDelegated(h.Service, GetLocalGatewayStatusHandler(sc))},
		{Method: http.MethodPost, Path: "/internal/v1/cosignal/workflow-instances/:id/steps/:stepId/external-materials", Handler: cosignalDelegated(h.Service, WorkflowExecutionHandler(sc, "research-materials"))},
		{Method: http.MethodGet, Path: "/internal/v1/cosignal/workflow-instances/:id/steps/:stepId/external-material-deliveries/:deliveryId", Handler: cosignalDelegated(h.Service, WorkflowExecutionHandler(sc, "research-delivery-status"))},
		{Method: http.MethodPost, Path: "/internal/v1/cosignal/oauth/token", Handler: h.Token},
		{Method: http.MethodGet, Path: "/internal/v1/cosignal/oauth/userinfo", Handler: h.UserInfo},
		{Method: http.MethodPost, Path: "/internal/v1/cosignal/oauth/revoke", Handler: h.Revoke},
		{Method: http.MethodPost, Path: "/internal/v1/cosignal/integrations/competitive-research/launches/redeem", Handler: redeemCosignalLaunch(sc, h.Service)},
	}
	for i := range routes {
		routes[i].Handler = verifier.Wrap(routes[i].Handler)
	}
	server.AddRoutes(routes)
}
