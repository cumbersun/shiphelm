package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

// AuthProvidersHandler returns enabled authentication providers without exposing any secret.
func AuthProvidersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		data := logic.NewAuthProvidersLogic(r.Context(), svcCtx).Providers()
		writeLifecycleSuccess(r, w, http.StatusOK, data)
	}
}

// GitHubOAuthLoginHandler issues a one-time CSRF state in Redis and redirects to GitHub authorize endpoint.
func GitHubOAuthLoginHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		q := r.URL.Query()
		returnTo := strings.TrimSpace(q.Get("return_to"))
		if returnTo == "" {
			returnTo = strings.TrimSpace(q.Get("redirect"))
		}
		res := logic.NewGitHubOAuthLogic(r.Context(), svcCtx).StartLogin(returnTo)
		if res.HTTPStatus != http.StatusFound {
			WriteLifecycleError(w, r, res.HTTPStatus, res.ErrorMessage)
			return
		}
		http.Redirect(w, r, res.RedirectURL, http.StatusFound)
	}
}

// GitHubOAuthCallbackHandler verifies CSRF state, exchanges code for GitHub user, issues Web session cookie, and redirects.
func GitHubOAuthCallbackHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		q := r.URL.Query()
		res := logic.NewGitHubOAuthLogic(r.Context(), svcCtx).Callback(
			q.Get("code"),
			q.Get("state"),
			q.Get("error"),
		)
		if res.SetCookie != nil {
			http.SetCookie(w, res.SetCookie)
		}
		if res.HTTPStatus != http.StatusFound {
			WriteLifecycleError(w, r, res.HTTPStatus, res.ErrorMessage)
			return
		}
		http.Redirect(w, r, res.RedirectURL, http.StatusFound)
	}
}
