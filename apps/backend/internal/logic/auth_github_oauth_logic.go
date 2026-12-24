package logic

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

const githubOAuthLoginPath = "/api/auth/github/login"

// AuthProvidersLogic resolves enabled authentication capabilities for public discovery.
type AuthProvidersLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewAuthProvidersLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AuthProvidersLogic {
	return &AuthProvidersLogic{ctx: ctx, svcCtx: svcCtx}
}

func (l *AuthProvidersLogic) Providers() *types.AuthProvidersData {
	if l == nil || l.svcCtx == nil {
		return &types.AuthProvidersData{}
	}
	cfg := l.svcCtx.Conf()
	ghEnabled := isGitHubOAuthReady(l.svcCtx)
	ghInfo := types.AuthGitHubProviderInfo{Enabled: ghEnabled}
	if ghEnabled {
		ghInfo.LoginURL = githubOAuthLoginPath
	}
	ssoEnabled := cfg.SSOEnabled() && l.svcCtx.SSOVerifier != nil && l.svcCtx.AuthCenter != nil
	return &types.AuthProvidersData{
		GitHub: ghInfo,
		Local:  types.AuthBasicProviderInfo{Enabled: isLocalAuthReady(l.svcCtx)},
		SSO:    types.AuthBasicProviderInfo{Enabled: ssoEnabled},
	}
}

// GitHubOAuthLogic implements GitHub OAuth login redirect and callback session issuance.
type GitHubOAuthLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGitHubOAuthLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GitHubOAuthLogic {
	return &GitHubOAuthLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

type GitHubOAuthStartResult struct {
	HTTPStatus   int
	RedirectURL  string
	ErrorMessage string
}

type GitHubOAuthCallbackResult struct {
	HTTPStatus   int
	RedirectURL  string
	SetCookie    *http.Cookie
	ErrorMessage string
}

func isGitHubOAuthReady(svcCtx *svc.ServiceContext) bool {
	if svcCtx == nil {
		return false
	}
	cfg := svcCtx.Conf()
	return cfg.GitHubOAuthEnabled() &&
		svcCtx.AuthCenter != nil &&
		svcCtx.OAuthStateStore != nil &&
		svcCtx.GitHubOAuthClient != nil &&
		svcCtx.UserIdentityRepo != nil
}

func (l *GitHubOAuthLogic) StartLogin(requestedReturnTo string) *GitHubOAuthStartResult {
	if !isGitHubOAuthReady(l.svcCtx) {
		return &GitHubOAuthStartResult{
			HTTPStatus:   http.StatusServiceUnavailable,
			ErrorMessage: "github oauth is not enabled",
		}
	}
	cfg := l.svcCtx.Conf()
	returnTo := resolveSafeReturnTo(requestedReturnTo, cfg.Auth.GitHub.ResolvedFrontendRedirectURL())

	state, err := l.svcCtx.OAuthStateStore.Issue(
		l.ctx,
		repo.IdentityProviderGitHub,
		returnTo,
		cfg.Auth.GitHub.EffectiveStateTTL(),
	)
	if err != nil {
		l.Errorf("[auth/github] issue oauth state failed: %v", aicpauth.SanitizeError(err, cfg.Auth.GitHub.ResolvedClientSecret()))
		return &GitHubOAuthStartResult{
			HTTPStatus:   http.StatusServiceUnavailable,
			ErrorMessage: "failed to initialize github login",
		}
	}

	authorizeURL, err := l.svcCtx.GitHubOAuthClient.AuthorizeURL(state)
	if err != nil {
		l.Errorf("[auth/github] build authorize url failed: %v", aicpauth.SanitizeError(err, cfg.Auth.GitHub.ResolvedClientSecret()))
		return &GitHubOAuthStartResult{
			HTTPStatus:   http.StatusInternalServerError,
			ErrorMessage: "failed to initialize github login",
		}
	}
	return &GitHubOAuthStartResult{
		HTTPStatus:  http.StatusFound,
		RedirectURL: authorizeURL,
	}
}

func (l *GitHubOAuthLogic) Callback(code, state, oauthErr string) *GitHubOAuthCallbackResult {
	if !isGitHubOAuthReady(l.svcCtx) {
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusServiceUnavailable,
			ErrorMessage: "github oauth is not enabled",
		}
	}
	cfg := l.svcCtx.Conf()
	clientSecret := cfg.Auth.GitHub.ResolvedClientSecret()

	if trimmedErr := strings.TrimSpace(oauthErr); trimmedErr != "" {
		l.Infof("[auth/github] provider returned oauth error: %s", aicpauth.RedactSecrets(trimmedErr, clientSecret, code))
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusUnauthorized,
			ErrorMessage: "github oauth authorization denied",
		}
	}

	state = strings.TrimSpace(state)
	if state == "" {
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusBadRequest,
			ErrorMessage: "missing oauth state",
		}
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusBadRequest,
			ErrorMessage: "missing oauth code",
		}
	}

	consumedState, err := l.svcCtx.OAuthStateStore.Consume(l.ctx, repo.IdentityProviderGitHub, state)
	if err != nil {
		if errors.Is(err, aicpauth.ErrInvalidOAuthState) {
			return &GitHubOAuthCallbackResult{
				HTTPStatus:   http.StatusUnauthorized,
				ErrorMessage: "invalid or expired oauth state",
			}
		}
		l.Errorf("[auth/github] consume oauth state failed: %v", aicpauth.SanitizeError(err, clientSecret, code))
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusServiceUnavailable,
			ErrorMessage: "oauth state verification unavailable",
		}
	}

	accessToken, err := l.svcCtx.GitHubOAuthClient.ExchangeCode(l.ctx, code)
	if err != nil {
		l.Errorf("[auth/github] token exchange failed: %v", aicpauth.SanitizeError(err, clientSecret, code))
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusUnauthorized,
			ErrorMessage: "github oauth token exchange failed",
		}
	}

	ghUser, err := l.svcCtx.GitHubOAuthClient.FetchUser(l.ctx, accessToken)
	if err != nil {
		l.Errorf("[auth/github] fetch user failed: %v", aicpauth.SanitizeError(err, clientSecret, code, accessToken))
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusUnauthorized,
			ErrorMessage: "github oauth user lookup failed",
		}
	}

	providerUserID := strconv.FormatInt(ghUser.ID, 10)
	bound, err := l.svcCtx.UserIdentityRepo.FindOrCreateUserByIdentity(l.ctx, repo.UpsertUserIdentityInput{
		Provider:       repo.IdentityProviderGitHub,
		ProviderUserID: providerUserID,
		ProviderLogin:  ghUser.Login,
		Email:          ghUser.Email,
		AvatarURL:      ghUser.AvatarURL,
	})
	if err != nil {
		if errors.Is(err, repo.ErrUserAccountInactive) {
			return &GitHubOAuthCallbackResult{
				HTTPStatus:   http.StatusForbidden,
				ErrorMessage: "account unavailable",
			}
		}
		l.Errorf("[auth/github] bind identity failed: %v", aicpauth.SanitizeError(err, clientSecret, code, accessToken))
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusInternalServerError,
			ErrorMessage: "failed to bind github user identity",
		}
	}

	if bootstrapGitHubID := cfg.Auth.ResolvedBootstrapAdminGitHubID(); bootstrapGitHubID != "" && providerUserID == bootstrapGitHubID {
		if l.svcCtx.SystemAdminBootstrapper == nil {
			l.Errorf("[auth/github] bootstrap admin matched but SystemAdminBootstrapper is not configured: user_id=%s", bound.UserID)
			return &GitHubOAuthCallbackResult{
				HTTPStatus:   http.StatusInternalServerError,
				ErrorMessage: "failed to bootstrap administrator role",
			}
		}
		granted, bootErr := l.svcCtx.SystemAdminBootstrapper.EnsureSystemAdmin(l.ctx, bound.UserID)
		if bootErr != nil {
			l.Errorf("[auth/github] bootstrap admin role grant failed: user_id=%s err=%v", bound.UserID, aicpauth.SanitizeError(bootErr, clientSecret, code, accessToken))
			return &GitHubOAuthCallbackResult{
				HTTPStatus:   http.StatusInternalServerError,
				ErrorMessage: "failed to bootstrap administrator role",
			}
		}
		l.Infof("[auth/github] bootstrap system admin ensured: user_id=%s granted=%t", bound.UserID, granted)
	}

	sessionToken, err := l.svcCtx.AuthCenter.Login(l.ctx, bound.UserKey, "")
	if err != nil {
		sanitizedErr := aicpauth.SanitizeError(err, clientSecret, code, accessToken, sessionToken)
		l.Errorf("[auth/github] issue session failed: user_id=%s err=%v", bound.UserID, sanitizedErr)
		if strings.Contains(err.Error(), "停用") {
			return &GitHubOAuthCallbackResult{
				HTTPStatus:   http.StatusForbidden,
				ErrorMessage: "account unavailable",
			}
		}
		return &GitHubOAuthCallbackResult{
			HTTPStatus:   http.StatusInternalServerError,
			ErrorMessage: "failed to issue user session",
		}
	}

	l.Infof("[auth/github] login succeeded: user_id=%s created=%t", bound.UserID, bound.Created)

	redirectTarget := resolveConfiguredRedirectTarget(consumedState.ReturnTo, cfg.Auth.GitHub.ResolvedFrontendRedirectURL())
	return &GitHubOAuthCallbackResult{
		HTTPStatus:  http.StatusFound,
		RedirectURL: redirectTarget,
		SetCookie:   buildAuthSessionCookie(cfg.Auth, sessionToken),
	}
}

func buildAuthSessionCookie(cfg config.AuthConfig, token string) *http.Cookie {
	cname := strings.TrimSpace(cfg.CookieName)
	if cname == "" {
		cname = "aicp_token"
	}
	maxAge := cfg.EffectiveSessionTTLSeconds()
	cookie := &http.Cookie{
		Name:     cname,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		Expires:  time.Now().Add(time.Duration(maxAge) * time.Second),
		HttpOnly: true,
		Secure:   cfg.CookieSecure,
		SameSite: parseSameSite(cfg.CookieSameSite),
	}
	if d := strings.TrimSpace(cfg.CookieDomain); d != "" {
		cookie.Domain = d
	}
	return cookie
}

// resolveSafeReturnTo only accepts user-supplied relative paths (starting with "/" and not "//")
// to prevent open-redirect attacks, falling back to the operator-configured frontend URL.
func resolveSafeReturnTo(requested, configuredDefault string) string {
	if isSafeRelativeRedirect(requested) {
		return strings.TrimSpace(requested)
	}
	return resolveConfiguredRedirectTarget("", configuredDefault)
}

func resolveConfiguredRedirectTarget(storedReturnTo, configuredDefault string) string {
	if isSafeRelativeRedirect(storedReturnTo) {
		return strings.TrimSpace(storedReturnTo)
	}
	if isSafeConfiguredRedirect(storedReturnTo) {
		return strings.TrimSpace(storedReturnTo)
	}
	if isSafeConfiguredRedirect(configuredDefault) {
		return strings.TrimSpace(configuredDefault)
	}
	return "/"
}

func isSafeRelativeRedirect(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return false
	}
	return !strings.ContainsAny(s, "\r\n\\")
}

func isSafeConfiguredRedirect(raw string) bool {
	s := strings.TrimSpace(raw)
	if isSafeRelativeRedirect(s) {
		return true
	}
	if s == "" || strings.ContainsAny(s, "\r\n\\") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
