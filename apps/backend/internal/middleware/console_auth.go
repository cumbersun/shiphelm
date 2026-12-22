package middleware

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest"
)

// NewConsoleAuthMiddleware reuses the explicit local dev Hook identity, while
// deployed environments require a verified browser cookie. Console membership
// is always enforced separately by the console handler.
func NewConsoleAuthMiddleware(sc *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if sc != nil && sc.Conf().Mode == "dev" && sc.Conf().Auth.DisableMiddleware && consoleLoopbackRequest(r) {
				uid := strings.TrimSpace(sc.Conf().Auth.HookUserId)
				if _, err := uuid.Parse(uid); err != nil {
					lifecyclehttp.WriteErrorWithData(w, r, 503, "本地免登需要配置有效的 HookUserId", map[string]string{"reason": "AUTH_UNAVAILABLE"})
					return
				}
				if spoofed, _ := checkIdentitySpoof(r, uid); spoofed {
					lifecyclehttp.WriteError(w, r, 403, ErrIdentitySpoof.Error())
					return
				}
				next(w, r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, uid)))
				return
			}
			if sc == nil || sc.AuthCenter == nil || sc.Conf().Auth.SSO.Debug {
				lifecyclehttp.WriteErrorWithData(w, r, 503, "后台需要有效的身份认证配置", map[string]string{"reason": "AUTH_UNAVAILABLE"})
				return
			}
			name := strings.TrimSpace(sc.Conf().Auth.CookieName)
			if name == "" {
				name = "aicp_token"
			}
			cookie, err := r.Cookie(name)
			// This fixed endpoint also serves ISH's server-to-server live JWT verification.
			if r.URL.Path == "/api/console/harness/identity" && err != nil {
				value := strings.TrimSpace(r.Header.Get("Authorization"))
				if len(value) > 7 && strings.EqualFold(value[:7], "Bearer ") {
					cookie = &http.Cookie{Name: name, Value: strings.TrimSpace(value[7:])}
					err = nil
				}
			}
			if err != nil || strings.TrimSpace(cookie.Value) == "" {
				lifecyclehttp.WriteError(w, r, 401, "请先登录")
				return
			}
			username, sessionID, userID, err := sc.AuthCenter.VerifyToken(r.Context(), cookie.Value)
			if err != nil {
				status, msg := mapAuthError(err)
				lifecyclehttp.WriteError(w, r, status, msg)
				return
			}
			row, err := resolveAuthenticatedUser(r.Context(), sc, userID, username)
			if err != nil {
				if errors.Is(err, errInactiveUser) {
					lifecyclehttp.WriteError(w, r, 403, "登录账号已停用")
				} else if model.IsNotFound(err) {
					lifecyclehttp.WriteError(w, r, 401, "登录账号不可用")
				} else {
					lifecyclehttp.WriteError(w, r, 503, "账号服务暂时不可用，请重试")
				}
				return
			}
			if row.DeletedAt.Valid || (row.Status != "ACTIVE" && row.Status != "") {
				lifecyclehttp.WriteError(w, r, 403, "登录账号已停用")
				return
			}
			if spoofed, _ := checkIdentitySpoof(r, row.Id); spoofed {
				lifecyclehttp.WriteError(w, r, 403, ErrIdentitySpoof.Error())
				return
			}
			ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, row.Id)
			ctx = context.WithValue(ctx, ctxkey.SsoUsernameKey, username)
			ctx = context.WithValue(ctx, ctxkey.SessionIDKey, sessionID)
			refreshAuthSession(w, r, sc, name, username, sessionID)
			next(w, r.WithContext(ctx))
		}
	}
}

// Use the actual peer address, never caller-supplied forwarding headers.
func consoleLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
