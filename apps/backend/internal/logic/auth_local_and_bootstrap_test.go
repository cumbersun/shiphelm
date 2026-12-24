package logic

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

type stubLocalCredentialRepo struct {
	users map[string]*repo.LocalCredentialUser
	err   error
}

func (r *stubLocalCredentialRepo) FindByUsername(_ context.Context, username string) (*repo.LocalCredentialUser, error) {
	if r.err != nil {
		return nil, r.err
	}
	u, ok := r.users[aicpauth.NormalizeLocalUsername(username)]
	if !ok {
		return nil, repo.ErrLocalCredentialNotFound
	}
	return u, nil
}

func (r *stubLocalCredentialRepo) UpsertLocalCredential(_ context.Context, _ repo.UpsertLocalCredentialInput) (*repo.BoundLocalUser, error) {
	return nil, errors.New("not implemented")
}

type stubSystemAdminBootstrapper struct {
	grantedUserIDs []string
	err            error
}

func (b *stubSystemAdminBootstrapper) EnsureSystemAdmin(_ context.Context, userID string) (bool, error) {
	if b.err != nil {
		return false, b.err
	}
	b.grantedUserIDs = append(b.grantedUserIDs, userID)
	return true, nil
}

func TestLoginLocalDisabledAndOSSSSODisabled(t *testing.T) {
	sc := &svc.ServiceContext{
		Config: config.Config{
			Profile: config.ProfileOSS,
		},
		AuthCenter: &stubAuthCenter{token: "unused-token"},
	}

	localRes := NewLoginLocalLogic(context.Background(), sc).LoginLocal("admin", "ShipHelm-Admin-2026!", "127.0.0.1")
	if localRes.HTTPStatus != http.StatusForbidden || localRes.SetCookie != nil {
		t.Fatalf("expected 403 when local auth disabled, got %+v", localRes)
	}

	ssoReq := httptest.NewRequest(http.MethodPost, "/api/auth/login/sso", nil)
	ssoReq.Header.Set("Auth-Username", "someone")
	ssoReq.Header.Set("Auth-Token", "fake-token")
	ssoRes := NewLoginSSOLogic(context.Background(), sc).LoginSSO(ssoReq)
	if ssoRes.HTTPStatus != http.StatusForbidden || ssoRes.SetCookie != nil {
		t.Fatalf("expected 403 when SSO disabled in OSS profile, got %+v", ssoRes)
	}
}

func TestLoginLocalAntiEnumerationRateLimitInactiveAndRedaction(t *testing.T) {
	const (
		validPassword         = "ShipHelm-Admin-2026!"
		wrongPassword         = "Wrong-Secret-Pass-99!"
		syntheticSessionToken = "synthetic-local-jwt-session-token-123"
	)

	hash, err := aicpauth.HashPassword(validPassword)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}

	var logBuf lockedBuffer
	prevWriter := logx.Reset()
	logx.SetWriter(logx.NewWriter(&logBuf))
	t.Cleanup(func() {
		logx.SetWriter(prevWriter)
	})

	limiter := aicpauth.NewMemoryLoginRateLimiter()
	sc := &svc.ServiceContext{
		Config: config.Config{
			Profile: config.ProfileOSS,
			Auth: config.AuthConfig{
				CookieName:     "shiphelm_token",
				CookieSecure:   true,
				CookieSameSite: "Lax",
				Local: config.AuthLocal{
					Enabled:                true,
					RateLimitMaxAttempts:   3,
					RateLimitWindowSeconds: 60,
				},
			},
		},
		AuthCenter:            &stubAuthCenter{token: syntheticSessionToken},
		LocalLoginRateLimiter: limiter,
		UserLocalCredentialRepo: &stubLocalCredentialRepo{
			users: map[string]*repo.LocalCredentialUser{
				"admin": {
					CredentialID:       "cred-1",
					UserID:             "u-admin",
					UserKey:            "local:admin",
					Username:           "admin",
					CredentialUsername: "admin",
					PasswordHash:       hash,
					Status:             "ACTIVE",
					Active:             true,
				},
				"disabled": {
					CredentialID:       "cred-2",
					UserID:             "u-disabled",
					UserKey:            "local:disabled",
					Username:           "disabled",
					CredentialUsername: "disabled",
					PasswordHash:       hash,
					Status:             "INACTIVE",
					Active:             false,
				},
			},
		},
	}

	l := NewLoginLocalLogic(context.Background(), sc)

	// 1. Unknown username and wrong password must produce identical 401 message (anti-enumeration).
	unknownRes := l.LoginLocal("missing-user", wrongPassword, "10.0.0.1")
	wrongRes := l.LoginLocal("admin", wrongPassword, "10.0.0.1")
	if unknownRes.HTTPStatus != http.StatusUnauthorized || wrongRes.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unknown/wrong password, got unknown=%d wrong=%d", unknownRes.HTTPStatus, wrongRes.HTTPStatus)
	}
	if unknownRes.ErrorMessage != wrongRes.ErrorMessage {
		t.Fatalf("error messages differ (enumeration risk): unknown=%q wrong=%q", unknownRes.ErrorMessage, wrongRes.ErrorMessage)
	}

	// 2. Inactive user with wrong password still returns uniform 401; with correct password returns 403.
	inactiveWrong := l.LoginLocal("disabled", wrongPassword, "10.0.0.2")
	if inactiveWrong.HTTPStatus != http.StatusUnauthorized || inactiveWrong.ErrorMessage != wrongRes.ErrorMessage {
		t.Fatalf("inactive user with wrong password should return uniform 401, got %+v", inactiveWrong)
	}
	inactiveRight := l.LoginLocal("disabled", validPassword, "10.0.0.2")
	if inactiveRight.HTTPStatus != http.StatusForbidden || inactiveRight.SetCookie != nil {
		t.Fatalf("inactive user with valid password should return 403, got %+v", inactiveRight)
	}

	// 3. Rate limit triggers 429 after maxAttempts failed attempts for same (IP, username).
	_ = l.LoginLocal("admin", wrongPassword, "10.0.0.1") // 2nd failure
	_ = l.LoginLocal("admin", wrongPassword, "10.0.0.1") // 3rd failure
	limitedRes := l.LoginLocal("admin", validPassword, "10.0.0.1")
	if limitedRes.HTTPStatus != http.StatusTooManyRequests || limitedRes.RetryAfter <= 0 || limitedRes.SetCookie != nil {
		t.Fatalf("expected 429 rate limit response, got %+v", limitedRes)
	}

	// 4. Successful login from an unblocked IP issues HttpOnly session cookie and resets failure counter.
	okRes := l.LoginLocal("Admin", validPassword, "10.0.0.9")
	if okRes.HTTPStatus != http.StatusOK || okRes.SetCookie == nil || okRes.Data == nil {
		t.Fatalf("expected 200 login response, got %+v", okRes)
	}
	if okRes.SetCookie.Name != "shiphelm_token" || !okRes.SetCookie.HttpOnly || okRes.SetCookie.Value != syntheticSessionToken {
		t.Fatalf("unexpected session cookie: %+v", okRes.SetCookie)
	}

	// 5. Session error containing secrets must be redacted before logging.
	scErr := *sc
	scErr.AuthCenter = &stubAuthCenter{
		token: syntheticSessionToken,
		err:   errors.New("redis failed pw=" + validPassword + " hash=" + hash + " tok=" + syntheticSessionToken),
	}
	errRes := NewLoginLocalLogic(context.Background(), &scErr).LoginLocal("admin", validPassword, "10.0.0.10")
	if errRes.HTTPStatus != http.StatusInternalServerError || errRes.SetCookie != nil {
		t.Fatalf("expected 500 on session error, got %+v", errRes)
	}

	allText := logBuf.String() + "\n" + unknownRes.ErrorMessage + "\n" + wrongRes.ErrorMessage + "\n" + errRes.ErrorMessage
	for _, secret := range []string{validPassword, wrongPassword, hash, syntheticSessionToken} {
		if strings.Contains(allText, secret) {
			t.Fatalf("logs or error responses leaked sensitive value %q:\n%s", secret, allText)
		}
	}
}

func TestGitHubOAuthBootstrapAdminOnlyGrantsMatchingID(t *testing.T) {
	baseSC := func(bootstrapID string, ghID int64, userID string, bootstrapper repo.SystemAdminBootstrapper) *svc.ServiceContext {
		return &svc.ServiceContext{
			Config: config.Config{
				Profile: config.ProfileOSS,
				Auth: config.AuthConfig{
					CookieName:             "shiphelm_token",
					CookieSecure:           true,
					CookieSameSite:         "Lax",
					BootstrapAdminGitHubID: bootstrapID,
					GitHub: config.AuthGitHub{
						Enabled:             true,
						ClientID:            "cid",
						ClientSecret:        "csecret",
						RedirectURL:         "https://shiphelm.example.com/api/auth/github/callback",
						FrontendRedirectURL: "/",
					},
				},
			},
			AuthCenter:        &stubAuthCenter{token: "sess-tok"},
			OAuthStateStore:   &stubOAuthStateStore{consumeState: &aicpauth.OAuthState{Provider: "github", ReturnTo: "/"}},
			GitHubOAuthClient: &stubGitHubClient{exchangeTok: "gh-tok", user: &aicpauth.GitHubUser{ID: ghID, Login: "user"}},
			UserIdentityRepo: &stubUserIdentityRepo{
				bound: &repo.BoundUserIdentity{UserID: userID, UserKey: "github:user", Username: "user", Status: "ACTIVE", Created: true},
			},
			SystemAdminBootstrapper: bootstrapper,
		}
	}

	// 1. Unconfigured SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID must NOT auto-promote first user.
	t.Setenv("SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID", "")
	boot1 := &stubSystemAdminBootstrapper{}
	res1 := NewGitHubOAuthLogic(context.Background(), baseSC("", 1001, "u-first", boot1)).Callback("code", "state", "")
	if res1.HTTPStatus != http.StatusFound || len(boot1.grantedUserIDs) != 0 {
		t.Fatalf("expected no auto-promotion when bootstrap ID unset: status=%d granted=%v", res1.HTTPStatus, boot1.grantedUserIDs)
	}

	// 2. Non-matching GitHub ID must NOT be granted admin.
	boot2 := &stubSystemAdminBootstrapper{}
	res2 := NewGitHubOAuthLogic(context.Background(), baseSC("2002", 1001, "u-other", boot2)).Callback("code", "state", "")
	if res2.HTTPStatus != http.StatusFound || len(boot2.grantedUserIDs) != 0 {
		t.Fatalf("expected no promotion for non-matching GitHub ID: status=%d granted=%v", res2.HTTPStatus, boot2.grantedUserIDs)
	}

	// 3. Matching GitHub ID IS granted admin.
	boot3 := &stubSystemAdminBootstrapper{}
	res3 := NewGitHubOAuthLogic(context.Background(), baseSC("2002", 2002, "u-admin", boot3)).Callback("code", "state", "")
	if res3.HTTPStatus != http.StatusFound || len(boot3.grantedUserIDs) != 1 || boot3.grantedUserIDs[0] != "u-admin" {
		t.Fatalf("expected admin grant for matching GitHub ID: status=%d granted=%v", res3.HTTPStatus, boot3.grantedUserIDs)
	}
}
