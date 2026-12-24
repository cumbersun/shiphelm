package config

import (
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/auth"

	"github.com/zeromicro/go-zero/core/stores/redis"
)

// RedisKeyConf is Redis connection plus business key prefix (same role as inner RedisKeyConf).
// 内嵌 go-zero redis.RedisConf：含 Host/Type/User/Pass/Tls 等；Redis 6+ ACL 时配置 User + Pass。
// Host 须为 addr:port；若 YAML 只写 Host=ip、Port=6379，由 NormalizeRedisAddr 拼接。
type RedisKeyConf struct {
	redis.RedisConf `json:",inline"`
	// Port 可选；与 Host 分开写时生效。Host 已含冒号（如 host:6379）则忽略本字段。
	Port int    `json:",optional"`
	Key  string `json:",optional"`
}

// AuthAPI mirrors pkg/auth.API for YAML unmarshalling.
type AuthAPI struct {
	Path   string `json:"path"`
	Method string `json:"method"`
}

// AuthSSO holds gateway header names and debug switches (spec §6.2).
type AuthSSO struct {
	UsernameHeader      string `json:"UsernameHeader,optional"`
	TokenHeader         string `json:"TokenHeader,optional"`
	DebugUsernameHeader string `json:"DebugUsernameHeader,optional"`
	DebugTokenHeader    string `json:"DebugTokenHeader,optional"`
	Debug               bool   `json:"Debug,optional"`
	// UserAllowList 仅用于 pkg/sso.Verifier：Debug 且走 Debug 头时，名单内用户可用本地假验票；不用于登录/中间件拦截。
	UserAllowList []string `json:"UserAllowList,optional"`
	// VerifyBaseURL optional override for SSO public token API (default hub-compatible URL).
	VerifyBaseURL string `json:"VerifyBaseURL,optional"`
}

// AuthJWT is JWT settings for pkg/auth.
type AuthJWT struct {
	HmacSecret string `json:"HmacSecret,optional"`
	Issuer     string `json:"Issuer,optional"`
}

// AuthConfig is outer auth: cookie, SSO headers, JWT, whitelist (spec §6).
type AuthConfig struct {
	CookieName           string `json:"CookieName,optional"`
	CookieDomain         string `json:"CookieDomain,optional"`
	CookieMaxAgeSeconds  int    `json:"CookieMaxAgeSeconds,optional"`
	CookieSecure         bool   `json:"CookieSecure,optional"`
	CookieSameSite       string `json:"CookieSameSite,optional"` // Strict | Lax | None
	TTLSeconds           int    `json:"TTLSeconds,optional"`
	MaxSessionCntPerUser int    `json:"MaxSessionCntPerUser,optional"`
	// APIWhiteList 身份认证白名单（不需要登录即可访问的接口）
	APIWhiteList []AuthAPI `json:"APIWhiteList,optional"`
	// PermissionWhiteList 权限校验白名单（需要登录，但不需要数据库权限配置的接口）
	PermissionWhiteList       []AuthAPI `json:"PermissionWhiteList,optional"`
	PermissionOnlySystemAdmin []AuthAPI `json:"PermissionOnlySystemAdmin,optional"`
	// PermissionEnforcedPrefixes 强制权限前缀：命中前缀的路径不吃 PermissionWhiteList
	// （含 Nacos 的 `/* GET` 全量白名单），必须走权限项/能力位校验（用例域 §4.0）。
	PermissionEnforcedPrefixes []string `json:"PermissionEnforcedPrefixes,optional"`
	JWT                       AuthJWT   `json:"JWT,optional"`
	SSO                       AuthSSO   `json:"SSO,optional"`
	// DisableMiddleware: when true, outer skips auth middleware (local rollback only, spec §12).
	DisableMiddleware bool   `json:"DisableMiddleware,optional"`
	HookUserId        string `json:"HookUserId,optional"`
	// AllowDemoUserIDFallback: when true, lifecycle may use X-Demo-User-Id if context has no userId.
	AllowDemoUserIDFallback bool `json:"AllowDemoUserIDFallback,optional"`
}

const defaultSessionTTLSeconds = 16 * 60 * 60

// EffectiveSessionTTLSeconds 用于 JWT 签发、Redis 会话 TTL，以及 SSO 下发 Cookie 的 Max-Age/Expires。
// 取 TTLSeconds 与 CookieMaxAgeSeconds 的较大值（任一大于 0 即参与比较），避免只调大其一导致「Cookie 很久但 token 一天过期」。
// 两者都未配置或均 ≤0 时默认 16 小时，与公司 SSO 连续无活动 16 小时失效保持一致。
func (a *AuthConfig) EffectiveSessionTTLSeconds() int {
	ttl := 0
	if a != nil {
		if a.TTLSeconds > ttl {
			ttl = a.TTLSeconds
		}
		if a.CookieMaxAgeSeconds > ttl {
			ttl = a.CookieMaxAgeSeconds
		}
	}
	if ttl <= 0 {
		ttl = defaultSessionTTLSeconds
	}
	return ttl
}

// AuthCore builds pkg/auth.CoreConfig.
func (a *AuthConfig) AuthCore() auth.CoreConfig {
	apis := make([]auth.API, 0, len(a.APIWhiteList))
	for _, x := range a.APIWhiteList {
		apis = append(apis, auth.API{Path: strings.TrimSpace(x.Path), Method: strings.ToUpper(strings.TrimSpace(x.Method))})
	}
	maxSess := a.MaxSessionCntPerUser
	if maxSess <= 0 {
		maxSess = 10
	}
	ttl := a.EffectiveSessionTTLSeconds()
	return auth.CoreConfig{
		MaxSessionCntPerUser: maxSess,
		JWT: auth.JWTConfig{
			HmacSecret: a.JWT.HmacSecret,
			Issuer:     a.JWT.Issuer,
		},
		TTLSeconds:   ttl,
		APIWhiteList: apis,
	}
}

// RedisEnabled reports whether Redis block is configured for session storage.
func (c *Config) RedisEnabled() bool {
	return c != nil && strings.TrimSpace(c.Redis.Host) != ""
}

// NormalizeRedisAddr fills RedisConf.Host as host:port when Host has no port segment.
// 未配置 Port 或端口为 0 时使用 6379。
func (c *Config) NormalizeRedisAddr() {
	if c == nil || !c.RedisEnabled() {
		return
	}
	h := strings.TrimSpace(c.Redis.Host)
	if h == "" {
		return
	}
	if strings.Contains(h, ":") {
		return
	}
	port := c.Redis.Port
	if port <= 0 {
		port = 6379
	}
	c.Redis.Host = fmt.Sprintf("%s:%d", h, port)
}

// SSOEnabled reports whether external SSO verification is explicitly configured.
// Unconfigured public/OSS deployments never fall back to an internal SSO URL.
func (c *Config) SSOEnabled() bool {
	if c == nil {
		return false
	}
	if configuredString(c.Auth.SSO.VerifyBaseURL) {
		return true
	}
	return !c.IsOSSProfile() && c.Mode == "dev" && c.Auth.SSO.Debug
}

// LocalAuthBypass requires an explicit non-OSS local development configuration.
func (c *Config) LocalAuthBypass() bool {
	return c != nil && !c.IsOSSProfile() && c.Mode == "dev" && c.Auth.DisableMiddleware && strings.TrimSpace(c.Auth.HookUserId) != ""
}

// ValidateRedisAndAuth enforces Redis、Key、默认库与 JWT 最小集（启用 Redis 时 JWT 必填，避免运行时 panic），
// 并在公开/生产配置下 fail-closed 拒绝危险认证调试旁路。
func (c *Config) ValidateRedisAndAuth() error {
	if c == nil {
		return errors.New("authentication configuration is required")
	}
	if c.IsOSSProfile() || c.Mode != "dev" {
		if c.Auth.DisableMiddleware {
			return errors.New("Auth.DisableMiddleware is forbidden in public or non-dev configurations")
		}
		if c.Auth.SSO.Debug {
			return errors.New("Auth.SSO.Debug is forbidden in public or non-dev configurations")
		}
		if c.Auth.AllowDemoUserIDFallback {
			return errors.New("Auth.AllowDemoUserIDFallback is forbidden in public or non-dev configurations")
		}
	}
	c.NormalizeRedisAddr()
	if !c.RedisEnabled() {
		return nil
	}
	if err := c.Redis.RedisConf.Validate(); err != nil {
		return fmt.Errorf("redis: %w", err)
	}
	if !c.HasDefaultDatabase() {
		return errors.New("Redis is enabled but Databases.default is not configured: auth requires PostgreSQL for users")
	}
	if strings.TrimSpace(c.Redis.Key) == "" {
		return errors.New("Redis.Key is required when Redis.Host is set")
	}
	if strings.TrimSpace(c.Auth.JWT.HmacSecret) == "" {
		return errors.New("Auth.JWT.HmacSecret is required when Redis is enabled")
	}
	if strings.TrimSpace(c.Auth.JWT.Issuer) == "" {
		return errors.New("Auth.JWT.Issuer is required when Redis is enabled")
	}
	return nil
}
