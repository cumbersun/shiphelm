package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/model"
	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
)

// ErrIdentitySpoof 身份伪造检测错误
var ErrIdentitySpoof = errors.New("身份验证失败，请求头中的用户身份与登录身份不一致，请重新登录")

// NewAuthMiddleware protects routes when ServiceContext has AuthCenter configured.
func NewAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Keep credentials only on a private request copy; go-zero may dump the original on errors.
			original := r
			r = r.Clone(r.Context())
			for _, name := range []string{"Authorization", "Cookie"} {
				if original.Header.Get(name) != "" {
					original.Header.Set(name, "[redacted]")
				}
			}
			if token := readBearerToken(r); strings.HasPrefix(token, inspectionauth.Prefix) {
				// go-zero can dump headers on 5xx/timeout. Redact its shared request
				// immediately, preserving the credential only on the downstream copy.
				inspectionRequest := r.Clone(r.Context())
				r.Header.Set("Authorization", "Bearer [redacted]")
				authenticateInspectionToken(w, inspectionRequest, next, svcCtx, token)
				return
			}
			if svcCtx != nil && svcCtx.Conf().LocalAuthBypass() {
				ctx := r.Context()
				hookUID := svcCtx.Conf().Auth.HookUserId
				ctx = context.WithValue(ctx, ctxkey.UserIDKey, hookUID)
				ctx = context.WithValue(ctx, ctxkey.SsoUsernameKey, resolveHookUsername(r.Context(), svcCtx, hookUID))

				// 身份伪造检测（dev 模式同样生效）
				if spoofed, headerUID := checkIdentitySpoof(r, hookUID); spoofed {
					logx.Severef("[security] identity spoof attempt (dev mode): header=%s hook=%s ip=%s path=%s", headerUID, hookUID, r.RemoteAddr, r.URL.Path)
					lifecyclehttp.WriteError(w, r.WithContext(ctx), http.StatusForbidden, ErrIdentitySpoof.Error())
					return
				}

				next(w, r.WithContext(ctx))
				return
			}
			if svcCtx == nil || svcCtx.AuthCenter == nil || svcCtx.Conf().Auth.DisableMiddleware {
				lifecyclehttp.WriteError(w, r, http.StatusServiceUnavailable, "authentication unavailable")
				return
			}
			if isWhitelisted(svcCtx, r.Method, r.URL.Path) {
				next(w, r)
				return
			}

			cookieName := strings.TrimSpace(svcCtx.Conf().Auth.CookieName)
			if cookieName == "" {
				cookieName = "aicp_token"
			}
			token := readToken(r, cookieName)
			if token == "" {
				lifecyclehttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized")
				return
			}
			ssoName, sessID, userID, err := svcCtx.AuthCenter.VerifyToken(r.Context(), token)
			if err != nil {
				status, msg := mapAuthError(err)
				lifecyclehttp.WriteError(w, r, status, msg)
				return
			}
			row, err := resolveAuthenticatedUser(r.Context(), svcCtx, userID, ssoName)
			if err != nil {
				if errors.Is(err, errInactiveUser) {
					lifecyclehttp.WriteError(w, r, http.StatusUnauthorized, "account unavailable")
					return
				}
				if model.IsNotFound(err) {
					lifecyclehttp.WriteUnauthorizedUserNotFound(w, r)
					return
				}
				lifecyclehttp.WriteErrorCause(w, r, http.StatusInternalServerError, err)
				return
			}
			ctx := r.Context()
			ctx = context.WithValue(ctx, ctxkey.UserIDKey, row.Id)
			ctx = context.WithValue(ctx, ctxkey.SsoUsernameKey, ssoName)
			ctx = context.WithValue(ctx, ctxkey.SessionIDKey, sessID)

			// 身份伪造检测：X-User-Id header 存在但与 JWT 身份不一致时拒绝
			if spoofed, headerUID := checkIdentitySpoof(r, row.Id); spoofed {
				logx.Severef("[security] identity spoof attempt: header=%s jwt=%s ip=%s path=%s", headerUID, row.Id, r.RemoteAddr, r.URL.Path)
				lifecyclehttp.WriteError(w, r.WithContext(ctx), http.StatusForbidden, ErrIdentitySpoof.Error())
				return
			}

			refreshAuthSession(w, r, svcCtx, cookieName, ssoName, sessID)
			next(w, r.WithContext(ctx))
		}
	}
}

func refreshAuthSession(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext, cookieName, ssoName, sessID string) {
	if svcCtx == nil || svcCtx.AuthCenter == nil {
		return
	}
	token, refreshed, err := svcCtx.AuthCenter.RefreshSession(r.Context(), ssoName, sessID)
	if err != nil {
		logx.Errorf("[auth] refresh session failed: user=%s session=%s path=%s err=%v", ssoName, sessID, r.URL.Path, err)
		return
	}
	if !refreshed {
		return
	}
	maxAge := svcCtx.Conf().Auth.EffectiveSessionTTLSeconds()
	cookie := &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		Expires:  time.Now().Add(time.Duration(maxAge) * time.Second),
		HttpOnly: true,
		Secure:   svcCtx.Conf().Auth.CookieSecure,
		SameSite: parseAuthCookieSameSite(svcCtx.Conf().Auth.CookieSameSite),
	}
	if domain := strings.TrimSpace(svcCtx.Conf().Auth.CookieDomain); domain != "" {
		cookie.Domain = domain
	}
	http.SetCookie(w, cookie)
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

func isWhitelisted(svcCtx *svc.ServiceContext, method, path string) bool {
	if aicpauth.IsBuiltinWhitelist(method, path) {
		return true
	}
	if svcCtx.AuthWhitelist != nil && svcCtx.AuthWhitelist.Check(method, path) {
		return true
	}
	return false
}

func readToken(r *http.Request, cookieName string) string {
	if c, err := r.Cookie(cookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return c.Value
	}
	const bearer = "Bearer "
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > len(bearer) && strings.EqualFold(h[:len(bearer)], bearer) {
		return strings.TrimSpace(h[len(bearer):])
	}
	return ""
}

// resolveAuthenticatedUser loads public.users by session user id, or by SSO user_key when id is missing or stale.
func resolveAuthenticatedUser(ctx context.Context, svcCtx *svc.ServiceContext, userID, ssoName string) (*model.Users, error) {
	if svcCtx.UsersModel == nil {
		return nil, errors.New("users model not configured")
	}
	uid := strings.TrimSpace(userID)
	if uid != "" {
		row, err := svcCtx.UsersModel.FindOne(ctx, uid)
		if err == nil {
			return activeAuthenticatedUser(row)
		}
		if !model.IsNotFound(err) {
			return nil, err
		}
	}
	key := repo.UserKeyFromSSOUsername(strings.TrimSpace(ssoName))
	if key == "" {
		return nil, model.ErrNotFound
	}
	row, err := svcCtx.UsersModel.FindOneByUserKey(ctx, key)
	if err != nil {
		return nil, err
	}
	return activeAuthenticatedUser(row)
}

func mapAuthError(err error) (int, string) {
	s := err.Error()
	if strings.Contains(s, "timeout") || strings.Contains(s, "connection refused") || strings.Contains(s, "i/o timeout") {
		return http.StatusServiceUnavailable, "service unavailable"
	}
	return http.StatusUnauthorized, "unauthorized"
}

// checkIdentitySpoof 检测 X-User-Id header 是否与已认证身份一致。
// header 不存在时返回 false（正常请求不需要此 header）。
// header 存在但值不匹配时返回 true，表示疑似身份伪造。
func checkIdentitySpoof(r *http.Request, authenticatedUID string) (spoofed bool, headerUID string) {
	headerUID = strings.TrimSpace(r.Header.Get("x-user-id"))
	if headerUID == "" {
		return false, ""
	}
	if headerUID != authenticatedUID {
		return true, headerUID
	}
	return false, headerUID
}

// resolveHookUsername 从 users 表查询 hook 模式下的用户名，结果进程级缓存。
var (
	hookUsernameOnce sync.Once
	hookUsername     string
)

func resolveHookUsername(ctx context.Context, svcCtx *svc.ServiceContext, userID string) string {
	if svcCtx == nil || svcCtx.UsersModel == nil {
		return ""
	}
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return ""
	}
	hookUsernameOnce.Do(func() {
		user, err := svcCtx.UsersModel.FindOne(ctx, uid)
		if err == nil && user != nil {
			hookUsername = user.Username
		}
	})
	return hookUsername
}

var errInactiveUser = errors.New("account unavailable")

func activeAuthenticatedUser(row *model.Users) (*model.Users, error) {
	if row == nil || row.DeletedAt.Valid || row.Status != "ACTIVE" {
		return nil, errInactiveUser
	}
	return row, nil
}
