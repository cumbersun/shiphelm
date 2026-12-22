package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/console"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/pkg/ishadminproxy"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest"
)

// ishAdminRoutes retains the bounded ISH protocol behind Console authorization.
func ishAdminRoutes(svcCtx *svc.ServiceContext) []rest.Route {
	settings := svcCtx.Conf().ISHAdmin
	proxy, err := ishadminproxy.New(settings.BaseURL, settings.PublicOrigin, func(r *http.Request) (string, string, error) {
		if svcCtx.AuthCenter == nil || svcCtx.Conf().Auth.DisableMiddleware {
			return "", "", errors.New("ISH_ADMIN_REQUIRES_LIVE_AUTH")
		}
		cookieName := strings.TrimSpace(svcCtx.Conf().Auth.CookieName)
		if cookieName == "" {
			cookieName = "aicp_token"
		}
		token := ""
		if cookie, e := r.Cookie(cookieName); e == nil && strings.TrimSpace(cookie.Value) != "" {
			token = cookie.Value
		} else {
			header := strings.TrimSpace(r.Header.Get("Authorization"))
			if len(header) > 7 && strings.EqualFold(header[:7], "Bearer ") {
				token = strings.TrimSpace(header[7:])
			}
		}
		if token == "" {
			return "", "", errors.New("AUTH_REQUIRED")
		}
		username, _, _, e := svcCtx.AuthCenter.VerifyToken(r.Context(), token)
		trusted, _ := r.Context().Value(ctxkey.SsoUsernameKey).(string)
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if e != nil || username == "" || username != trusted || userID == "" {
			return "", "", errors.New("AUTH_REQUIRED")
		}
		return repo.UserKeyFromSSOUsername(username), token, nil
	})
	store := &console.Store{DB: svcCtx.DefaultDB}
	guarded := middleware.NewConsoleAuthMiddleware(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
		store.HarnessHandler(ishadminproxy.IsTrialRoute(r.URL.Path, r.Method), proxy).ServeHTTP(w, r)
	})
	handler := func(w http.ResponseWriter, r *http.Request) {
		if !settings.Enabled {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == ishadminproxy.Prefix || r.URL.Path == ishadminproxy.Prefix+"/" {
			ishadminproxy.RedirectLegacyEntry(w, r)
			return
		}
		if err != nil {
			http.Error(w, "ISH_ADMIN_NOT_CONFIGURED", 503)
			return
		}
		guarded(w, r)
	}
	routes := make([]rest.Route, 0)
	for path, method := range ishadminproxy.Routes() {
		// go-zero normalizes trailing slashes at registration and lookup.
		// Keep both spellings in the proxy allowlist, but register the page once.
		if path == ishadminproxy.Prefix {
			continue
		}
		routes = append(routes, rest.Route{Method: method, Path: path, Handler: handler})
	}
	return routes
}
