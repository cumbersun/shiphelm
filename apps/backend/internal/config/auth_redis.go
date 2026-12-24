package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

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
	Enabled             *bool  `json:"Enabled,optional"`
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

// AuthLocal configures explicit opt-in local password login and bootstrap local admin creation.
// Self-registration is locked off; bootstrap admin password is always redacted when formatted.
type AuthLocal struct {
	Enabled                bool   `json:"Enabled,optional"`
	AllowSelfRegister      bool   `json:"AllowSelfRegister,optional"`
	BootstrapAdminUsername string `json:"BootstrapAdminUsername,optional"`
	BootstrapAdminPassword string `json:"BootstrapAdminPassword,optional"`
	RateLimitMaxAttempts   int    `json:"RateLimitMaxAttempts,optional"`
	RateLimitWindowSeconds int    `json:"RateLimitWindowSeconds,optional"`
}

// String redacts BootstrapAdminPassword so formatting config structs never leaks credentials.
func (l AuthLocal) String() string {
	passState := "<empty>"
	if l.ResolvedBootstrapAdminPassword() != "" {
		passState = "[redacted]"
	}
	return fmt.Sprintf("AuthLocal{Enabled:%t AllowSelfRegister:%t BootstrapAdminUsername:%q BootstrapAdminPassword:%s}",
		l.ResolvedEnabled(), l.AllowSelfRegister, l.ResolvedBootstrapAdminUsername(), passState)
}

// GoString redacts BootstrapAdminPassword for %#v formatting.
func (l AuthLocal) GoString() string {
	return l.String()
}

// ResolvedEnabled returns whether local password login is explicitly enabled via env override or YAML.
func (l AuthLocal) ResolvedEnabled() bool {
	if raw := strings.TrimSpace(os.Getenv("SHIPHELM_LOCAL_AUTH_ENABLED")); raw != "" {
		switch strings.ToLower(raw) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return l.Enabled
}

// ResolvedBootstrapAdminUsername returns the explicit bootstrap local admin username.
func (l AuthLocal) ResolvedBootstrapAdminUsername() string {
	return firstConfiguredString(os.Getenv("SHIPHELM_LOCAL_ADMIN_USERNAME"), l.BootstrapAdminUsername)
}

// ResolvedBootstrapAdminPassword returns the explicit bootstrap local admin password verbatim
// (without trimming intentional password whitespace, while ignoring unexpanded ${...} YAML placeholders).
func (l AuthLocal) ResolvedBootstrapAdminPassword() string {
	if raw, ok := os.LookupEnv("SHIPHELM_LOCAL_ADMIN_PASSWORD"); ok && raw != "" {
		return raw
	}
	trimmed := strings.TrimSpace(l.BootstrapAdminPassword)
	if trimmed == "" || strings.HasPrefix(trimmed, "${") {
		return ""
	}
	return l.BootstrapAdminPassword
}

// HasBootstrapAdmin reports whether both explicit bootstrap local admin credentials are provided.
func (l AuthLocal) HasBootstrapAdmin() bool {
	return l.ResolvedBootstrapAdminUsername() != "" && l.ResolvedBootstrapAdminPassword() != ""
}

// EffectiveRateLimitMaxAttempts returns the failed-login attempt cap per window (default 10).
func (l AuthLocal) EffectiveRateLimitMaxAttempts() int {
	if l.RateLimitMaxAttempts <= 0 {
		return auth.DefaultLocalLoginMaxAttempts
	}
	return l.RateLimitMaxAttempts
}

// EffectiveRateLimitWindow returns the rate-limit window for failed local logins (default 5 minutes).
func (l AuthLocal) EffectiveRateLimitWindow() time.Duration {
	if l.RateLimitWindowSeconds <= 0 {
		return auth.DefaultLocalLoginWindow
	}
	return time.Duration(l.RateLimitWindowSeconds) * time.Second
}

// AuthJWT is JWT settings for pkg/auth.
type AuthJWT struct {
	HmacSecret string `json:"HmacSecret,optional"`
	Issuer     string `json:"Issuer,optional"`
}

// AuthGitHub configures public self-hosted GitHub OAuth login.
// All sensitive fields support environment variable overrides and are redacted when formatted.
type AuthGitHub struct {
	Enabled             bool     `json:"Enabled,optional"`
	ClientID            string   `json:"ClientID,optional"`
	ClientSecret        string   `json:"ClientSecret,optional"`
	RedirectURL         string   `json:"RedirectURL,optional"`
	FrontendRedirectURL string   `json:"FrontendRedirectURL,optional"`
	Scopes              []string `json:"Scopes,optional"`
	AuthorizeBaseURL    string   `json:"AuthorizeBaseURL,optional"`
	TokenBaseURL        string   `json:"TokenBaseURL,optional"`
	APIBaseURL          string   `json:"APIBaseURL,optional"`
	StateTTLSeconds     int      `json:"StateTTLSeconds,optional"`
	TimeoutSeconds      int      `json:"TimeoutSeconds,optional"`
}

// String redacts ClientSecret so formatting config structs never leaks OAuth secrets.
func (g AuthGitHub) String() string {
	secretState := "<empty>"
	if configuredString(g.ResolvedClientSecret()) {
		secretState = "[redacted]"
	}
	return fmt.Sprintf("AuthGitHub{Enabled:%t ClientID:%q ClientSecret:%s RedirectURL:%q FrontendRedirectURL:%q}",
		g.ResolvedEnabled(), g.ResolvedClientID(), secretState, g.ResolvedRedirectURL(), g.ResolvedFrontendRedirectURL())
}

// GoString redacts ClientSecret for %#v formatting.
func (g AuthGitHub) GoString() string {
	return g.String()
}

// ResolvedEnabled returns whether GitHub OAuth is requested via env override or YAML config.
func (g AuthGitHub) ResolvedEnabled() bool {
	if raw := strings.TrimSpace(os.Getenv("SHIPHELM_GITHUB_OAUTH_ENABLED")); raw != "" {
		switch strings.ToLower(raw) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return g.Enabled
}

// ResolvedClientID returns the GitHub OAuth App client ID (env SHIPHELM_GITHUB_CLIENT_ID takes precedence).
func (g AuthGitHub) ResolvedClientID() string {
	return firstConfiguredString(os.Getenv("SHIPHELM_GITHUB_CLIENT_ID"), g.ClientID)
}

// ResolvedClientSecret returns the GitHub OAuth App client secret (env SHIPHELM_GITHUB_CLIENT_SECRET takes precedence).
func (g AuthGitHub) ResolvedClientSecret() string {
	return firstConfiguredString(os.Getenv("SHIPHELM_GITHUB_CLIENT_SECRET"), g.ClientSecret)
}

// ResolvedRedirectURL returns the OAuth callback URL registered in GitHub OAuth App.
func (g AuthGitHub) ResolvedRedirectURL() string {
	return firstConfiguredString(os.Getenv("SHIPHELM_GITHUB_REDIRECT_URL"), g.RedirectURL)
}

// ResolvedFrontendRedirectURL returns the post-login frontend redirect URL (defaults to "/").
func (g AuthGitHub) ResolvedFrontendRedirectURL() string {
	if u := firstConfiguredString(os.Getenv("SHIPHELM_GITHUB_FRONTEND_REDIRECT_URL"), g.FrontendRedirectURL); u != "" {
		return u
	}
	return "/"
}

// ResolvedAuthorizeBaseURL returns the GitHub OAuth authorize host (defaults to https://github.com).
func (g AuthGitHub) ResolvedAuthorizeBaseURL() string {
	if u := firstConfiguredString(os.Getenv("SHIPHELM_GITHUB_AUTHORIZE_BASE_URL"), g.AuthorizeBaseURL); u != "" {
		return u
	}
	return "https://github.com"
}

// ResolvedTokenBaseURL returns the GitHub OAuth token host (defaults to https://github.com).
func (g AuthGitHub) ResolvedTokenBaseURL() string {
	if u := firstConfiguredString(os.Getenv("SHIPHELM_GITHUB_TOKEN_BASE_URL"), g.TokenBaseURL); u != "" {
		return u
	}
	return "https://github.com"
}

// ResolvedAPIBaseURL returns the GitHub REST API base URL (defaults to https://api.github.com).
func (g AuthGitHub) ResolvedAPIBaseURL() string {
	if u := firstConfiguredString(os.Getenv("SHIPHELM_GITHUB_API_BASE_URL"), g.APIBaseURL); u != "" {
		return u
	}
	return "https://api.github.com"
}

// ResolvedScopes returns the OAuth scopes to request (defaults to read:user, user:email).
func (g AuthGitHub) ResolvedScopes() []string {
	out := make([]string, 0, len(g.Scopes))
	for _, s := range g.Scopes {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return []string{"read:user", "user:email"}
	}
	return out
}

// EffectiveStateTTL returns the Redis TTL for one-time CSRF state tokens (default 10 minutes).
func (g AuthGitHub) EffectiveStateTTL() time.Duration {
	if g.StateTTLSeconds <= 0 {
		return 10 * time.Minute
	}
	return time.Duration(g.StateTTLSeconds) * time.Second
}

// EffectiveTimeout returns the HTTP client timeout for GitHub OAuth API calls (default 10 seconds).
func (g AuthGitHub) EffectiveTimeout() time.Duration {
	if g.TimeoutSeconds <= 0 {
		return 10 * time.Second
	}
	return time.Duration(g.TimeoutSeconds) * time.Second
}

// AuthConfig is outer auth: cookie, SSO headers, GitHub OAuth, JWT, whitelist (spec §6).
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
	PermissionEnforcedPrefixes []string   `json:"PermissionEnforcedPrefixes,optional"`
	JWT                        AuthJWT    `json:"JWT,optional"`
	SSO                        AuthSSO    `json:"SSO,optional"`
	GitHub                     AuthGitHub `json:"GitHub,optional"`
	Local                      AuthLocal  `json:"Local,optional"`
	BootstrapAdminGitHubID     string     `json:"BootstrapAdminGitHubID,optional"`
	// DisableMiddleware: when true, outer skips auth middleware (local rollback only, spec §12).
	DisableMiddleware bool   `json:"DisableMiddleware,optional"`
	HookUserId        string `json:"HookUserId,optional"`
	// AllowDemoUserIDFallback: when true, lifecycle may use X-Demo-User-Id if context has no userId.
	AllowDemoUserIDFallback bool `json:"AllowDemoUserIDFallback,optional"`
}

// ResolvedBootstrapAdminGitHubID returns the explicit GitHub user ID allowed to bootstrap
// platform SYSTEM_ADMIN privileges (env SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID takes precedence).
func (a AuthConfig) ResolvedBootstrapAdminGitHubID() string {
	return firstConfiguredString(os.Getenv("SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID"), a.BootstrapAdminGitHubID)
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

// SSOEnabled reports whether external SSO verification is explicitly enabled and configured.
// Open-source deployments default Auth.SSO.Enabled to false and never fall back to an internal SSO URL.
func (c *Config) SSOEnabled() bool {
	if c == nil {
		return false
	}
	if c.Auth.SSO.Enabled != nil {
		if !*c.Auth.SSO.Enabled {
			return false
		}
		if configuredString(c.Auth.SSO.VerifyBaseURL) {
			return true
		}
		return !c.IsOSSProfile() && c.Mode == "dev" && c.Auth.SSO.Debug
	}
	if c.IsOSSProfile() {
		return false
	}
	if configuredString(c.Auth.SSO.VerifyBaseURL) {
		return true
	}
	return c.Mode == "dev" && c.Auth.SSO.Debug
}

// GitHubOAuthEnabled reports whether public GitHub OAuth login is enabled and fully configured.
func (c *Config) GitHubOAuthEnabled() bool {
	if c == nil || !c.Auth.GitHub.ResolvedEnabled() {
		return false
	}
	return c.Auth.GitHub.ResolvedClientID() != "" &&
		c.Auth.GitHub.ResolvedClientSecret() != "" &&
		c.Auth.GitHub.ResolvedRedirectURL() != ""
}

// LocalAuthEnabled reports whether explicit local password/account login is enabled.
func (c *Config) LocalAuthEnabled() bool {
	return c != nil && c.Auth.Local.ResolvedEnabled()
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
	if c.Auth.Local.AllowSelfRegister {
		return errors.New("Auth.Local.AllowSelfRegister is forbidden: public self-registration is disabled")
	}
	if c.Auth.SSO.Enabled != nil && *c.Auth.SSO.Enabled && c.IsOSSProfile() && !configuredString(c.Auth.SSO.VerifyBaseURL) {
		return errors.New("Auth.SSO.VerifyBaseURL is required when Auth.SSO.Enabled is true in OSS profile")
	}
	if rawGHAdminID := c.Auth.ResolvedBootstrapAdminGitHubID(); rawGHAdminID != "" {
		id, err := strconv.ParseInt(rawGHAdminID, 10, 64)
		if err != nil || id <= 0 {
			return errors.New("SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID must be a positive numeric GitHub user ID")
		}
	}
	localAdminUser := c.Auth.Local.ResolvedBootstrapAdminUsername()
	localAdminPass := c.Auth.Local.ResolvedBootstrapAdminPassword()
	if (localAdminUser != "") != (localAdminPass != "") {
		return errors.New("both SHIPHELM_LOCAL_ADMIN_USERNAME and SHIPHELM_LOCAL_ADMIN_PASSWORD must be configured together")
	}
	if localAdminUser != "" && localAdminPass != "" {
		normUser, err := auth.ValidateLocalUsername(localAdminUser)
		if err != nil {
			return fmt.Errorf("SHIPHELM_LOCAL_ADMIN_USERNAME: %w", err)
		}
		if err := auth.ValidateLocalPasswordStrength(localAdminPass, normUser); err != nil {
			return fmt.Errorf("SHIPHELM_LOCAL_ADMIN_PASSWORD: %w", err)
		}
	}
	c.NormalizeRedisAddr()
	if c.Auth.Local.ResolvedEnabled() && !c.RedisEnabled() {
		return errors.New("Redis is required when Auth.Local is enabled")
	}
	if c.Auth.GitHub.ResolvedEnabled() {
		if c.Auth.GitHub.ResolvedClientID() == "" {
			return errors.New("Auth.GitHub.ClientID is required when GitHub OAuth is enabled")
		}
		if c.Auth.GitHub.ResolvedClientSecret() == "" {
			return errors.New("Auth.GitHub.ClientSecret is required when GitHub OAuth is enabled")
		}
		if c.Auth.GitHub.ResolvedRedirectURL() == "" {
			return errors.New("Auth.GitHub.RedirectURL is required when GitHub OAuth is enabled")
		}
		if !c.RedisEnabled() {
			return errors.New("Redis is required when Auth.GitHub is enabled")
		}
	}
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
