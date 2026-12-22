package middleware

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
)

type agentAPICredentialAuthRow struct {
	CredentialType string         `gorm:"column:credential_type"`
	ID             string         `gorm:"column:id"`
	UserID         string         `gorm:"column:user_id"`
	SecretHash     string         `gorm:"column:secret_hash"`
	ScopesRaw      []byte         `gorm:"column:scopes"`
	AllowedRaw     []byte         `gorm:"column:allowed_clients"`
	Status         string         `gorm:"column:status"`
	ExpiresAt      sql.NullTime   `gorm:"column:expires_at"`
	DeletedAt      sql.NullTime   `gorm:"column:deleted_at"`
	RevokedAt      sql.NullTime   `gorm:"column:revoked_at"`
	UserKey        sql.NullString `gorm:"column:user_key"`
	Username       sql.NullString `gorm:"column:username"`
	SessionUserID  sql.NullString `gorm:"column:session_user_id"`
	UserStatus     sql.NullString `gorm:"column:user_status"`
}

// NewAgentMCPUserAuthMiddleware authenticates Agent MCP user traffic with either
// a platform session or a user-managed API credential.
func NewAgentMCPUserAuthMiddleware(svcCtx *svc.ServiceContext) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// The outer HTTP logger retains this request and dumps it on errors.
			// Preserve authentication inputs on one private copy, including user
			// sessions when authentication fails before the service-token check.
			var authRequest *http.Request
			for _, header := range []string{"Authorization", "Cookie", agentMCPServiceTokenHeader} {
				if len(r.Header.Values(header)) == 0 {
					continue
				}
				if authRequest == nil {
					authRequest = r.Clone(r.Context())
				}
				r.Header.Set(header, "[redacted]")
			}
			if authRequest != nil {
				r = authRequest
			}
			// P1a：当前空间由管道注入（前端 → limen 调用上下文 → agent-mcp → 这里），
			// 模型不再需要抄 36 位 UUID。**不是权限来源**：下游仍要与 authorized_space_ids 比对。
			// 头缺席是正常情况（limen 缺变量时静默跳过该出站键），下游必须能回退到模型入参。
			//
			// 必须放在所有认证分支**之前**：本中间件有两条认证路径——`amcp_` 前缀的
			// Bearer 走 API 凭据，cookie / 普通 Bearer 走平台会话。最初只加在 API 凭据
			// 分支里，而 abee/limen 传的是用户平台会话 token，走的正是另一条，
			// 于是整条产品链路上管道注入压根不生效（2026-08-30 复盘发现）。
			// 提到分支之前既覆盖两条真实路径，也覆盖 DisableMiddleware 的本地开发路径，
			// 且以后新增认证方式不会再漏。
			if callerSpace := strings.TrimSpace(r.Header.Get("X-Codrive-Space-Id")); callerSpace != "" {
				r = r.WithContext(context.WithValue(r.Context(), ctxkey.CallerSpaceIDKey, callerSpace))
			}
			hookUserID := ""
			if svcCtx != nil {
				hookUserID = svcCtx.Conf().Auth.HookUserId
			}
			if svcCtx != nil && svcCtx.Conf().LocalAuthBypass() {
				ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, hookUserID)
				ctx = context.WithValue(ctx, ctxkey.AgentMCPAuthKey, ctxkey.AgentMCPAuth{AuthMode: agentcredential.AuthModePlatformSession})
				if spoofed, headerUID := checkIdentitySpoof(r, hookUserID); spoofed {
					logx.Severef("[security] agent identity spoof attempt (dev mode): header=%s hook=%s ip=%s path=%s", headerUID, hookUserID, r.RemoteAddr, r.URL.Path)
					lifecyclehttp.WriteError(w, r.WithContext(ctx), http.StatusForbidden, ErrIdentitySpoof.Error())
					return
				}
				next(w, r.WithContext(ctx))
				return
			}

			if svcCtx == nil || svcCtx.Conf().Auth.DisableMiddleware {
				lifecyclehttp.WriteError(w, r, http.StatusServiceUnavailable, "authentication unavailable")
				return
			}
			cookieName := strings.TrimSpace(svcCtx.Conf().Auth.CookieName)
			if cookieName == "" {
				cookieName = "aicp_token"
			}
			cookieToken := readCookieToken(r, cookieName)
			bearerToken := readBearerToken(r)

			// API credentials are self-contained backend credentials. Route them
			// before cookies and SSO so stale browser state or an SSO outage cannot
			// make an otherwise valid external MCP credential unavailable.
			if agentcredential.HasSecretPrefix(bearerToken) {
				if handled := authenticateAgentAPICredential(w, r, next, svcCtx, bearerToken); handled {
					return
				}
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "agent credential is invalid")
				return
			}
			if svcCtx.AuthCenter == nil {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "AUTH_SERVICE_UNAVAILABLE", "platform authentication is unavailable")
				return
			}
			if cookieToken != "" {
				if handled := authenticateAgentPlatformSession(w, r, next, svcCtx, cookieName, cookieToken); handled {
					return
				}
			}
			if bearerToken != "" {
				if handled := authenticateAgentPlatformSession(w, r, next, svcCtx, cookieName, bearerToken); handled {
					return
				}
			}

			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "agent credential is invalid")
		}
	}
}

func authenticateAgentPlatformSession(w http.ResponseWriter, r *http.Request, next http.HandlerFunc, svcCtx *svc.ServiceContext, cookieName, token string) bool {
	ssoName, sessID, userID, err := svcCtx.AuthCenter.VerifyToken(r.Context(), token)
	if err != nil {
		status, message := mapAuthError(err)
		if status != http.StatusUnauthorized {
			lifecyclehttp.WriteError(w, r, status, message)
			return true
		}
		return false
	}
	row, err := resolveAuthenticatedUser(r.Context(), svcCtx, userID, ssoName)
	if err != nil {
		if errors.Is(err, errInactiveUser) {
			lifecyclehttp.WriteError(w, r, http.StatusUnauthorized, "account unavailable")
			return true
		}
		if model.IsNotFound(err) {
			lifecyclehttp.WriteUnauthorizedUserNotFound(w, r)
			return true
		}
		lifecyclehttp.WriteErrorCause(w, r, http.StatusInternalServerError, err)
		return true
	}
	ctx := r.Context()
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, row.Id)
	ctx = context.WithValue(ctx, ctxkey.SsoUsernameKey, ssoName)
	ctx = context.WithValue(ctx, ctxkey.SessionIDKey, sessID)
	ctx = context.WithValue(ctx, ctxkey.AgentMCPAuthKey, ctxkey.AgentMCPAuth{AuthMode: agentcredential.AuthModePlatformSession})
	if spoofed, headerUID := checkIdentitySpoof(r, row.Id); spoofed {
		logx.Severef("[security] agent identity spoof attempt: header=%s jwt=%s ip=%s path=%s", headerUID, row.Id, r.RemoteAddr, r.URL.Path)
		lifecyclehttp.WriteError(w, r.WithContext(ctx), http.StatusForbidden, ErrIdentitySpoof.Error())
		return true
	}
	refreshAuthSession(w, r, svcCtx, cookieName, ssoName, sessID)
	next(w, r.WithContext(ctx))
	return true
}

func authenticateAgentAPICredential(w http.ResponseWriter, r *http.Request, next http.HandlerFunc, svcCtx *svc.ServiceContext, secret string) bool {
	credentialID := agentcredential.ParseCredentialID(secret)
	if credentialID == "" || svcCtx == nil || svcCtx.DefaultDB == nil {
		return false
	}
	var row agentAPICredentialAuthRow
	err := svcCtx.DefaultDB.WithContext(r.Context()).Table("agent_api_credentials AS c").
		Select("c.id, c.user_id, c.secret_hash, c.scopes, c.allowed_clients, c.status, c.expires_at, c.deleted_at, c.revoked_at, u.user_key, u.username, u.id AS session_user_id, u.status AS user_status, c.credential_type").
		Joins("JOIN users u ON u.id = c.user_id AND u.deleted_at IS NULL").
		Where("c.id = ?", credentialID).
		Take(&row).Error
	if err != nil || !row.UserStatus.Valid || row.UserStatus.String != "ACTIVE" {
		return false
	}
	if row.DeletedAt.Valid || strings.TrimSpace(row.Status) != agentcredential.CredentialStatusActive {
		return false
	}
	if row.RevokedAt.Valid && strings.TrimSpace(row.Status) == agentcredential.CredentialStatusRevoked {
		return false
	}
	if row.ExpiresAt.Valid && !row.ExpiresAt.Time.After(nowUTC()) {
		return false
	}
	scopes := decodeJSONStringArray(row.ScopesRaw)
	if agentcredential.HasBugReadScope(scopes) && (!agentcredential.IsBugReadOnly(scopes) || !row.ExpiresAt.Valid || row.RevokedAt.Valid) {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(row.SecretHash)), []byte(agentcredential.HashSecret(secret))) != 1 {
		return false
	}
	allowedClients := decodeJSONStringArray(row.AllowedRaw)
	if !agentcredential.IsAllowedClient(allowedClients, r.Header.Get("X-MCP-Client-ID")) {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "agent credential is not allowed for this MCP client")
		return true
	}
	ctx := r.Context()
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, strings.TrimSpace(row.UserID))
	ctx = context.WithValue(ctx, ctxkey.AgentMCPAuthKey, ctxkey.AgentMCPAuth{
		AuthMode:           agentcredential.AuthModeAPICredential,
		CredentialID:       strings.TrimSpace(row.ID),
		PersonalCredential: row.CredentialType == agentcredential.CredentialTypePersonal && !agentcredential.HasBugReadScope(scopes),
		Scopes:             scopes,
	})
	if spoofed, headerUID := checkIdentitySpoof(r, strings.TrimSpace(row.UserID)); spoofed {
		logx.Severef("[security] agent credential spoof attempt: header=%s user=%s ip=%s path=%s", headerUID, row.UserID, r.RemoteAddr, r.URL.Path)
		lifecyclehttp.WriteError(w, r.WithContext(ctx), http.StatusForbidden, ErrIdentitySpoof.Error())
		return true
	}
	_ = svcCtx.DefaultDB.WithContext(r.Context()).Table("agent_api_credentials").
		Where("id = ?", row.ID).
		Updates(map[string]any{"last_used_at": nowUTC(), "updated_at": nowUTC()}).Error
	next(w, r.WithContext(ctx))
	return true
}

func readCookieToken(r *http.Request, cookieName string) string {
	if c, err := r.Cookie(cookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func readBearerToken(r *http.Request) string {
	const bearer = "Bearer "
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > len(bearer) && strings.EqualFold(h[:len(bearer)], bearer) {
		return strings.TrimSpace(h[len(bearer):])
	}
	return ""
}

func decodeJSONStringArray(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	return values
}

func nowUTC() time.Time {
	return time.Now().UTC()
}
