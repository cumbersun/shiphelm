package logic

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type stubOAuthStateStore struct {
	issuedReturnTo string
	consumeState   *aicpauth.OAuthState
	consumeErr     error
}

func (s *stubOAuthStateStore) Issue(_ context.Context, _ string, returnTo string, _ time.Duration) (string, error) {
	s.issuedReturnTo = returnTo
	return "stub-state-token", nil
}

func (s *stubOAuthStateStore) Consume(_ context.Context, _, _ string) (*aicpauth.OAuthState, error) {
	if s.consumeErr != nil {
		return nil, s.consumeErr
	}
	return s.consumeState, nil
}

type stubGitHubClient struct {
	authorizeURL string
	exchangeTok  string
	exchangeErr  error
	user         *aicpauth.GitHubUser
	userErr      error
}

func (c *stubGitHubClient) AuthorizeURL(state string) (string, error) {
	if c.authorizeURL != "" {
		return c.authorizeURL + "?state=" + state, nil
	}
	return "https://github.com/login/oauth/authorize?state=" + state, nil
}

func (c *stubGitHubClient) ExchangeCode(_ context.Context, _ string) (string, error) {
	return c.exchangeTok, c.exchangeErr
}

func (c *stubGitHubClient) FetchUser(_ context.Context, _ string) (*aicpauth.GitHubUser, error) {
	return c.user, c.userErr
}

type stubUserIdentityRepo struct {
	bound *repo.BoundUserIdentity
	err   error
}

func (r *stubUserIdentityRepo) FindByProviderUserID(_ context.Context, _, _ string) (*repo.UserIdentityRecord, error) {
	return nil, repo.ErrUserIdentityNotFound
}

func (r *stubUserIdentityRepo) FindOrCreateUserByIdentity(_ context.Context, _ repo.UpsertUserIdentityInput) (*repo.BoundUserIdentity, error) {
	return r.bound, r.err
}

type stubAuthCenter struct {
	token string
	err   error
}

func (c *stubAuthCenter) Login(_ context.Context, _, _ string) (string, error) {
	return c.token, c.err
}

func (c *stubAuthCenter) LoginDelegated(_ context.Context, _, _ string, _ time.Duration) (string, error) {
	return "", errors.New("not implemented")
}

func (c *stubAuthCenter) Logout(_ context.Context, _, _ string) error { return nil }
func (c *stubAuthCenter) LogoutAll(_ context.Context, _ string) error { return nil }
func (c *stubAuthCenter) VerifyToken(_ context.Context, _ string) (string, string, string, error) {
	return "", "", "", errors.New("not implemented")
}
func (c *stubAuthCenter) RefreshSession(_ context.Context, _, _ string) (string, bool, error) {
	return "", false, nil
}

func TestAuthProvidersAndDisabledGitHubOAuth(t *testing.T) {
	sc := &svc.ServiceContext{
		Config: config.Config{
			Profile: config.ProfileOSS,
		},
	}

	providers := NewAuthProvidersLogic(context.Background(), sc).Providers()
	if providers.GitHub.Enabled || providers.GitHub.LoginURL != "" {
		t.Fatalf("expected github disabled, got %+v", providers.GitHub)
	}
	if providers.Local.Enabled || providers.SSO.Enabled {
		t.Fatalf("expected local and sso disabled, got %+v", providers)
	}

	startRes := NewGitHubOAuthLogic(context.Background(), sc).StartLogin("/spaces")
	if startRes.HTTPStatus != http.StatusServiceUnavailable {
		t.Fatalf("StartLogin status=%d want 503", startRes.HTTPStatus)
	}

	cbRes := NewGitHubOAuthLogic(context.Background(), sc).Callback("code", "state", "")
	if cbRes.HTTPStatus != http.StatusServiceUnavailable {
		t.Fatalf("Callback status=%d want 503", cbRes.HTTPStatus)
	}
}

func TestGitHubOAuthOpenRedirectSanitization(t *testing.T) {
	stateStore := &stubOAuthStateStore{}
	sc := &svc.ServiceContext{
		Config: config.Config{
			Auth: config.AuthConfig{
				GitHub: config.AuthGitHub{
					Enabled:             true,
					ClientID:            "cid",
					ClientSecret:        "csecret",
					RedirectURL:         "https://shiphelm.example.com/api/auth/github/callback",
					FrontendRedirectURL: "/workbench",
				},
			},
		},
		AuthCenter:        &stubAuthCenter{},
		OAuthStateStore:   stateStore,
		GitHubOAuthClient: &stubGitHubClient{},
		UserIdentityRepo:  &stubUserIdentityRepo{},
	}

	l := NewGitHubOAuthLogic(context.Background(), sc)

	for _, bad := range []string{"https://evil.example.com", "//evil.example.com/path", "/ok\r\nSet-Cookie: bad=1", `\/evil`} {
		res := l.StartLogin(bad)
		if res.HTTPStatus != http.StatusFound {
			t.Fatalf("StartLogin(%q) status=%d want 302", bad, res.HTTPStatus)
		}
		if stateStore.issuedReturnTo != "/workbench" {
			t.Fatalf("StartLogin(%q) issuedReturnTo=%q want /workbench", bad, stateStore.issuedReturnTo)
		}
	}

	res := l.StartLogin("/spaces/abc?tab=list")
	if res.HTTPStatus != http.StatusFound || stateStore.issuedReturnTo != "/spaces/abc?tab=list" {
		t.Fatalf("valid relative return_to not preserved: status=%d returnTo=%q", res.HTTPStatus, stateStore.issuedReturnTo)
	}
}

func TestGitHubOAuthLogAndErrorRedaction(t *testing.T) {
	const (
		syntheticSecret       = "synthetic-oauth-client-secret-999"
		syntheticCode         = "synthetic-oauth-code-888"
		syntheticAccessToken  = "synthetic-oauth-access-token-777"
		syntheticSessionToken = "synthetic-web-session-jwt-666"
	)

	var logBuf lockedBuffer
	prevWriter := logx.Reset()
	logx.SetWriter(logx.NewWriter(&logBuf))
	t.Cleanup(func() {
		logx.SetWriter(prevWriter)
	})

	baseCfg := config.Config{
		Auth: config.AuthConfig{
			CookieName:     "shiphelm_token",
			CookieSecure:   true,
			CookieSameSite: "Lax",
			GitHub: config.AuthGitHub{
				Enabled:             true,
				ClientID:            "cid",
				ClientSecret:        syntheticSecret,
				RedirectURL:         "https://shiphelm.example.com/api/auth/github/callback",
				FrontendRedirectURL: "/",
			},
		},
	}

	// 1. ExchangeCode failure echoing client_secret and code.
	scExchangeErr := &svc.ServiceContext{
		Config:            baseCfg,
		AuthCenter:        &stubAuthCenter{},
		OAuthStateStore:   &stubOAuthStateStore{consumeState: &aicpauth.OAuthState{Provider: "github", ReturnTo: "/"}},
		GitHubOAuthClient: &stubGitHubClient{exchangeErr: errors.New("upstream rejected secret=" + syntheticSecret + " code=" + syntheticCode)},
		UserIdentityRepo:  &stubUserIdentityRepo{},
	}
	res1 := NewGitHubOAuthLogic(context.Background(), scExchangeErr).Callback(syntheticCode, "state-1", "")
	if res1.HTTPStatus != http.StatusUnauthorized || res1.SetCookie != nil {
		t.Fatalf("unexpected exchange error response: %+v", res1)
	}

	// 2. FetchUser failure echoing access_token.
	scUserErr := &svc.ServiceContext{
		Config:          baseCfg,
		AuthCenter:      &stubAuthCenter{},
		OAuthStateStore: &stubOAuthStateStore{consumeState: &aicpauth.OAuthState{Provider: "github", ReturnTo: "/"}},
		GitHubOAuthClient: &stubGitHubClient{
			exchangeTok: syntheticAccessToken,
			userErr:     errors.New("bad bearer " + syntheticAccessToken),
		},
		UserIdentityRepo: &stubUserIdentityRepo{},
	}
	res2 := NewGitHubOAuthLogic(context.Background(), scUserErr).Callback(syntheticCode, "state-2", "")
	if res2.HTTPStatus != http.StatusUnauthorized || res2.SetCookie != nil {
		t.Fatalf("unexpected user error response: %+v", res2)
	}

	// 3. Inactive account rejected with 403 and no cookie.
	scInactive := &svc.ServiceContext{
		Config:          baseCfg,
		AuthCenter:      &stubAuthCenter{},
		OAuthStateStore: &stubOAuthStateStore{consumeState: &aicpauth.OAuthState{Provider: "github", ReturnTo: "/"}},
		GitHubOAuthClient: &stubGitHubClient{
			exchangeTok: syntheticAccessToken,
			user:        &aicpauth.GitHubUser{ID: 7, Login: "disabled-user"},
		},
		UserIdentityRepo: &stubUserIdentityRepo{err: repo.ErrUserAccountInactive},
	}
	res3 := NewGitHubOAuthLogic(context.Background(), scInactive).Callback(syntheticCode, "state-3", "")
	if res3.HTTPStatus != http.StatusForbidden || res3.SetCookie != nil {
		t.Fatalf("expected 403 for inactive user, got %+v", res3)
	}

	// 4. Successful login must not log session token or secrets.
	scOK := &svc.ServiceContext{
		Config:          baseCfg,
		AuthCenter:      &stubAuthCenter{token: syntheticSessionToken},
		OAuthStateStore: &stubOAuthStateStore{consumeState: &aicpauth.OAuthState{Provider: "github", ReturnTo: "/spaces"}},
		GitHubOAuthClient: &stubGitHubClient{
			exchangeTok: syntheticAccessToken,
			user:        &aicpauth.GitHubUser{ID: 8, Login: "octocat"},
		},
		UserIdentityRepo: &stubUserIdentityRepo{
			bound: &repo.BoundUserIdentity{UserID: "u-8", UserKey: "github:8", Username: "octocat", Status: "ACTIVE", Created: true},
		},
	}
	res4 := NewGitHubOAuthLogic(context.Background(), scOK).Callback(syntheticCode, "state-4", "")
	if res4.HTTPStatus != http.StatusFound || res4.SetCookie == nil || res4.SetCookie.Value != syntheticSessionToken {
		t.Fatalf("expected successful callback with session cookie, got %+v", res4)
	}

	allOutput := logBuf.String() + "\n" + res1.ErrorMessage + "\n" + res2.ErrorMessage + "\n" + res3.ErrorMessage
	for _, secret := range []string{syntheticSecret, syntheticCode, syntheticAccessToken, syntheticSessionToken} {
		if strings.Contains(allOutput, secret) {
			t.Fatalf("logs or error responses leaked sensitive value %q:\n%s", secret, allOutput)
		}
	}
}
