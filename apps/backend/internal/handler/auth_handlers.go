package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func LoginSSOHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		res := logic.NewLoginSSOLogic(r.Context(), svcCtx).LoginSSO(r)
		if res.SetCookie != nil {
			http.SetCookie(w, res.SetCookie)
		}
		if res.HTTPStatus != http.StatusOK {
			WriteLifecycleError(w, r, res.HTTPStatus, res.ErrorMessage)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, types.AuthLoginSSOData{Token: res.Token})
	}
}

func LogoutHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx == nil || svcCtx.AuthCenter == nil {
			WriteLifecycleError(w, r, http.StatusServiceUnavailable, "auth not configured")
			return
		}
		ssoName, _ := r.Context().Value(ctxkey.SsoUsernameKey).(string)
		sessID, _ := r.Context().Value(ctxkey.SessionIDKey).(string)
		if strings.TrimSpace(ssoName) == "" || strings.TrimSpace(sessID) == "" {
			WriteLifecycleError(w, r, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err := svcCtx.AuthCenter.Logout(r.Context(), ssoName, sessID); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		clearAuthCookie(w, r, svcCtx)
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"success": true})
	}
}

func LogoutAllHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx == nil || svcCtx.AuthCenter == nil {
			WriteLifecycleError(w, r, http.StatusServiceUnavailable, "auth not configured")
			return
		}
		ssoName, _ := r.Context().Value(ctxkey.SsoUsernameKey).(string)
		if strings.TrimSpace(ssoName) == "" {
			WriteLifecycleError(w, r, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err := svcCtx.AuthCenter.LogoutAll(r.Context(), ssoName); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		clearAuthCookie(w, r, svcCtx)
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"success": true})
	}
}

func UserMeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if strings.TrimSpace(uid) == "" {
			WriteLifecycleError(w, r, http.StatusUnauthorized, "unauthorized")
			return
		}
		data, err := logic.NewUserMeLogic(r.Context(), svcCtx).Me(uid)
		if err != nil {
			if model.IsNotFound(err) {
				WriteLifecycleUserNotFound(w, r)
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}

func clearAuthCookie(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext) {
	cname := strings.TrimSpace(svcCtx.Conf().Auth.CookieName)
	if cname == "" {
		cname = "aicp_token"
	}
	names := uniqueStrings(cname, "GATEXSSO", "GATEXSSO-USER")
	domains := uniqueStrings("", strings.TrimSpace(svcCtx.Conf().Auth.CookieDomain))
	for _, name := range names {
		for _, domain := range domains {
			cookie := &http.Cookie{
				Name:     name,
				Value:    "",
				Path:     "/",
				MaxAge:   -1,
				HttpOnly: true,
				Secure:   svcCtx.Conf().Auth.CookieSecure,
				SameSite: parseAuthCookieSameSite(svcCtx.Conf().Auth.CookieSameSite),
			}
			if domain != "" {
				cookie.Domain = domain
			}
			http.SetCookie(w, cookie)
		}
	}
}

func uniqueStrings(values ...string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func parseAuthCookieSameSite(value string) http.SameSite {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "strict":
		return http.SameSiteStrictMode
	case "none":
		return http.SameSiteNoneMode
	default:
		return http.SameSiteLaxMode
	}
}
