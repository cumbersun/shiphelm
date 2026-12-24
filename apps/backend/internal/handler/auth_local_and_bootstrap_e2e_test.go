package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/middleware"
	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"gorm.io/gorm"
)

// sqliteRoleAssignmentsModel queries the real role_assignments + user_group_members tables in SQLite,
// mirroring model.RoleAssignmentsModel.IsSystemAdmin.
type sqliteRoleAssignmentsModel struct {
	db *gorm.DB
}

func (m sqliteRoleAssignmentsModel) IsSystemAdmin(ctx context.Context, userID string) (bool, error) {
	var cnt int64
	err := m.db.WithContext(ctx).
		Table("role_assignments ra").
		Joins("JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id").
		Where("ugm.user_id = ? AND ra.role_type = 'SYSTEM_ADMIN' AND ra.deleted_at IS NULL AND ugm.deleted_at IS NULL", userID).
		Count(&cnt).Error
	return cnt > 0, err
}

func (m sqliteRoleAssignmentsModel) IsSpaceAdmin(context.Context, string, string) (bool, error) {
	return false, nil
}

func (m sqliteRoleAssignmentsModel) ListSpaceAdminSpaceIDs(context.Context, string) ([]string, error) {
	return []string{}, nil
}

func (m sqliteRoleAssignmentsModel) IsSpaceOwner(context.Context, string, string) (bool, error) {
	return false, nil
}

func openAuthBootstrapE2EDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared&_pragma=foreign_keys(1)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	ddls := []string{
		`CREATE TABLE users (
			id TEXT PRIMARY KEY,
			user_key TEXT NOT NULL UNIQUE,
			username TEXT NOT NULL,
			avatar_url TEXT,
			department TEXT,
			status TEXT NOT NULL DEFAULT 'ACTIVE',
			last_login_at DATETIME,
			deleted_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			extra TEXT NOT NULL DEFAULT '{}'
		)`,
		`CREATE TABLE user_identities (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			provider TEXT NOT NULL,
			provider_user_id TEXT NOT NULL,
			provider_login TEXT NOT NULL DEFAULT '',
			email TEXT NOT NULL DEFAULT '',
			avatar_url TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (provider, provider_user_id)
		)`,
		`CREATE TABLE user_local_credentials (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE user_groups (
			id TEXT PRIMARY KEY,
			space_id TEXT,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			group_type TEXT NOT NULL,
			created_by TEXT NOT NULL DEFAULT '',
			updated_by TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME
		)`,
		`CREATE TABLE user_group_members (
			id TEXT PRIMARY KEY,
			user_group_id TEXT NOT NULL,
			user_id TEXT NOT NULL,
			joined_by TEXT NOT NULL DEFAULT '',
			joined_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME
		)`,
		`CREATE TABLE role_assignments (
			id TEXT PRIMARY KEY,
			role_type TEXT NOT NULL,
			resource_id TEXT,
			user_group_id TEXT NOT NULL,
			granted_by TEXT NOT NULL DEFAULT '',
			granted_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			expires_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			deleted_at DATETIME
		)`,
		`CREATE TABLE user_roles (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			role_id TEXT NOT NULL,
			deleted_at DATETIME
		)`,
		`CREATE TABLE roles (
			id TEXT PRIMARY KEY,
			role_key TEXT NOT NULL,
			name TEXT NOT NULL,
			category TEXT,
			status TEXT NOT NULL DEFAULT 'ACTIVE',
			deleted_at DATETIME
		)`,
	}
	for _, ddl := range ddls {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("exec ddl: %v", err)
		}
	}
	return db
}

func TestLocalLoginBootstrapAdminAndOSSSSOIsolationE2E(t *testing.T) {
	const (
		adminUsername = "bootstrap-admin"
		adminPassword = "ShipHelm-Bootstrap-2026!"
		wrongPassword = "Wrong-Bootstrap-2026!"
	)

	var logCapture e2eLogCapture
	prevLogWriter := logx.Reset()
	logx.SetWriter(logx.NewWriter(&logCapture))
	t.Cleanup(func() {
		logx.SetWriter(prevLogWriter)
	})

	mr := miniredis.RunT(t)
	db := openAuthBootstrapE2EDB(t)
	rds := redis.MustNewRedis(redis.RedisConf{Host: mr.Addr(), Type: "node"})
	usersModel := &sqliteUsersModel{db: db}
	credRepo := repo.NewUserLocalCredentialRepository(db)
	adminBootstrapper := repo.NewSystemAdminBootstrapper(db)

	ssoDisabled := false
	cfg := config.Config{
		Profile: config.ProfileOSS,
		Auth: config.AuthConfig{
			CookieName:           "shiphelm_token",
			CookieSecure:         true,
			CookieSameSite:       "Lax",
			TTLSeconds:           3600,
			MaxSessionCntPerUser: 5,
			JWT: config.AuthJWT{
				HmacSecret: "synthetic-e2e-local-auth-jwt-secret",
				Issuer:     "shiphelm",
			},
			SSO: config.AuthSSO{
				Enabled: &ssoDisabled,
			},
			Local: config.AuthLocal{
				Enabled:                false,
				RateLimitMaxAttempts:   5,
				RateLimitWindowSeconds: 60,
			},
		},
	}

	authCenter := aicpauth.NewAuthCenter(rds, "shiphelm-local-e2e", cfg.Auth.AuthCore(), repo.NewAuthUserStore(usersModel))
	svcCtx := &svc.ServiceContext{
		Config:                  cfg,
		DefaultDB:               db,
		Redis:                   rds,
		AuthCenter:              authCenter,
		AuthWhitelist:           aicpauth.NewWhiteList(nil),
		LocalLoginRateLimiter:   aicpauth.NewRedisLoginRateLimiter(rds, "shiphelm-local-e2e"),
		UserLocalCredentialRepo: credRepo,
		SystemAdminBootstrapper: adminBootstrapper,
		RoleAssignmentsModel:    sqliteRoleAssignmentsModel{db: db},
		BusinessScopeRepo:       e2eBusinessScopeRepo{allowedSpaceID: "space-1", allowedBusinessID: "biz-1"},
	}
	svcCtx.UsersModel = usersModel

	authMw := middleware.NewAuthMiddleware(svcCtx)
	permMw := middleware.NewPermissionMiddleware(svcCtx)
	protected := func(h http.HandlerFunc) http.HandlerFunc {
		return authMw(permMw(h))
	}

	// 1. Default OSS profile: local & SSO both disabled in /api/auth/providers and rejected with 403.
	{
		rec := httptest.NewRecorder()
		AuthProvidersHandler(svcCtx)(rec, httptest.NewRequest(http.MethodGet, "/api/auth/providers", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/auth/providers status=%d body=%s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Data struct {
				GitHub struct {
					Enabled bool `json:"enabled"`
				} `json:"github"`
				Local struct {
					Enabled bool `json:"enabled"`
				} `json:"local"`
				SSO struct {
					Enabled bool `json:"enabled"`
				} `json:"sso"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode providers: %v", err)
		}
		if resp.Data.GitHub.Enabled || resp.Data.Local.Enabled || resp.Data.SSO.Enabled {
			t.Fatalf("expected all providers disabled by default, got %+v", resp.Data)
		}

		// Local login rejected when disabled.
		body := bytes.NewBufferString(`{"username":"bootstrap-admin","password":"ShipHelm-Bootstrap-2026!"}`)
		recLocal := httptest.NewRecorder()
		LoginLocalHandler(svcCtx)(recLocal, httptest.NewRequest(http.MethodPost, "/api/auth/login/local", body))
		if recLocal.Code != http.StatusForbidden {
			t.Fatalf("POST /api/auth/login/local when disabled status=%d want 403 body=%s", recLocal.Code, recLocal.Body.String())
		}

		// SSO login rejected in OSS profile.
		ssoReq := httptest.NewRequest(http.MethodPost, "/api/auth/login/sso", nil)
		ssoReq.Header.Set("Auth-Username", "legacy-user")
		ssoReq.Header.Set("Auth-Token", "legacy-token")
		recSSO := httptest.NewRecorder()
		LoginSSOHandler(svcCtx)(recSSO, ssoReq)
		if recSSO.Code != http.StatusForbidden {
			t.Fatalf("POST /api/auth/login/sso in OSS profile status=%d want 403 body=%s", recSSO.Code, recSSO.Body.String())
		}
	}

	// 2. Enable local auth + run idempotent bootstrap local admin twice.
	t.Setenv("SHIPHELM_LOCAL_AUTH_ENABLED", "true")
	bound1, granted1, err := repo.BootstrapLocalAdmin(context.Background(), credRepo, adminBootstrapper, adminUsername, adminPassword)
	if err != nil || !bound1.Created || !granted1 {
		t.Fatalf("first BootstrapLocalAdmin failed: bound=%+v granted=%v err=%v", bound1, granted1, err)
	}
	bound2, granted2, err := repo.BootstrapLocalAdmin(context.Background(), credRepo, adminBootstrapper, adminUsername, adminPassword)
	if err != nil || bound2.Created || granted2 || bound2.UserID != bound1.UserID {
		t.Fatalf("second BootstrapLocalAdmin not idempotent: bound=%+v granted=%v err=%v", bound2, granted2, err)
	}

	// Verify /api/auth/providers now exposes local.enabled=true while sso.enabled=false.
	{
		rec := httptest.NewRecorder()
		AuthProvidersHandler(svcCtx)(rec, httptest.NewRequest(http.MethodGet, "/api/auth/providers", nil))
		var resp struct {
			Data struct {
				Local struct {
					Enabled bool `json:"enabled"`
				} `json:"local"`
				SSO struct {
					Enabled bool `json:"enabled"`
				} `json:"sso"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode providers: %v", err)
		}
		if !resp.Data.Local.Enabled || resp.Data.SSO.Enabled {
			t.Fatalf("expected local.enabled=true sso.enabled=false, got %+v", resp.Data)
		}
	}

	// 3. Wrong password returns 401 and no cookie.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login/local",
			bytes.NewBufferString(fmt.Sprintf(`{"username":%q,"password":%q}`, adminUsername, wrongPassword)))
		req.RemoteAddr = "127.0.0.1:40001"
		rec := httptest.NewRecorder()
		LoginLocalHandler(svcCtx)(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password status=%d want 401 body=%s", rec.Code, rec.Body.String())
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Fatalf("wrong password must not set cookie: %+v", rec.Result().Cookies())
		}
	}

	// 4. Correct credentials issue HttpOnly cookie, /api/user/me confirms is_super_admin=true.
	loginLocal := func(remoteAddr string) *http.Cookie {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login/local",
			bytes.NewBufferString(fmt.Sprintf(`{"username":%q,"password":%q}`, adminUsername, adminPassword)))
		req.RemoteAddr = remoteAddr
		rec := httptest.NewRecorder()
		LoginLocalHandler(svcCtx)(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("valid local login status=%d want 200 body=%s", rec.Code, rec.Body.String())
		}
		var cookie *http.Cookie
		for _, c := range rec.Result().Cookies() {
			if c.Name == "shiphelm_token" && c.Value != "" {
				cookie = c
			}
		}
		if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
			t.Fatalf("expected HttpOnly SameSite=Lax shiphelm_token cookie, got %+v", cookie)
		}
		return cookie
	}

	cookie1 := loginLocal("127.0.0.1:40002")
	{
		req := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
		req.AddCookie(cookie1)
		rec := httptest.NewRecorder()
		protected(UserMeHandler(svcCtx))(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/user/me status=%d body=%s", rec.Code, rec.Body.String())
		}
		var meResp struct {
			Data struct {
				UserID       string `json:"userId"`
				Username     string `json:"username"`
				IsSuperAdmin bool   `json:"is_super_admin"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &meResp); err != nil {
			t.Fatalf("decode /api/user/me: %v", err)
		}
		if meResp.Data.UserID != bound1.UserID || !meResp.Data.IsSuperAdmin {
			t.Fatalf("expected bootstrapped local admin with is_super_admin=true, got %+v", meResp.Data)
		}
	}

	// 5. Logout revokes session -> reusing old cookie returns 401.
	{
		logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		logoutReq.AddCookie(cookie1)
		logoutRec := httptest.NewRecorder()
		protected(LogoutHandler(svcCtx))(logoutRec, logoutReq)
		if logoutRec.Code != http.StatusOK {
			t.Fatalf("POST /api/auth/logout status=%d body=%s", logoutRec.Code, logoutRec.Body.String())
		}

		afterReq := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
		afterReq.AddCookie(cookie1)
		afterRec := httptest.NewRecorder()
		protected(UserMeHandler(svcCtx))(afterRec, afterReq)
		if afterRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 after logout, got %d body=%s", afterRec.Code, afterRec.Body.String())
		}
	}

	// 6. Logout-all revokes multiple concurrent local sessions.
	cookieA := loginLocal("127.0.0.1:40003")
	cookieB := loginLocal("127.0.0.1:40004")
	{
		logoutAllReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout-all", nil)
		logoutAllReq.AddCookie(cookieA)
		logoutAllRec := httptest.NewRecorder()
		protected(LogoutAllHandler(svcCtx))(logoutAllRec, logoutAllReq)
		if logoutAllRec.Code != http.StatusOK {
			t.Fatalf("POST /api/auth/logout-all status=%d body=%s", logoutAllRec.Code, logoutAllRec.Body.String())
		}
		for idx, c := range []*http.Cookie{cookieA, cookieB} {
			req := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
			req.AddCookie(c)
			rec := httptest.NewRecorder()
			protected(UserMeHandler(svcCtx))(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("cookie[%d] expected 401 after logout-all, got %d", idx, rec.Code)
			}
		}
	}

	// 7. Logs must never contain plaintext passwords, password hash, or session tokens.
	storedCred, err := credRepo.FindByUsername(context.Background(), adminUsername)
	if err != nil {
		t.Fatalf("FindByUsername: %v", err)
	}
	logs := logCapture.String()
	for _, secret := range []string{adminPassword, wrongPassword, storedCred.PasswordHash, cookie1.Value, cookieA.Value, cookieB.Value} {
		if strings.Contains(logs, secret) {
			t.Fatalf("logs leaked sensitive value %q:\n%s", secret, logs)
		}
	}
}

func TestGitHubOAuthBootstrapAdminE2E(t *testing.T) {
	mr := miniredis.RunT(t)
	db := openAuthBootstrapE2EDB(t)
	rds := redis.MustNewRedis(redis.RedisConf{Host: mr.Addr(), Type: "node"})
	usersModel := &sqliteUsersModel{db: db}

	// Mock GitHub OAuth + API server serving two different GitHub users by code.
	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			_ = r.ParseForm()
			code := r.FormValue("code")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fmt.Sprintf(`{"access_token":"tok-%s","token_type":"bearer"}`, code)))
		case "/user":
			w.Header().Set("Content-Type", "application/json")
			switch r.Header.Get("Authorization") {
			case "Bearer tok-code-1001":
				_, _ = w.Write([]byte(`{"id":1001,"login":"first-user","email":"first@example.com"}`))
			case "Bearer tok-code-2002":
				_, _ = w.Write([]byte(`{"id":2002,"login":"target-admin","email":"admin@example.com"}`))
			default:
				http.Error(w, "unknown token", http.StatusUnauthorized)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGH.Close()

	cfg := config.Config{
		Profile: config.ProfileOSS,
		Auth: config.AuthConfig{
			CookieName:           "shiphelm_token",
			CookieSecure:         true,
			CookieSameSite:       "Lax",
			TTLSeconds:           3600,
			MaxSessionCntPerUser: 5,
			JWT: config.AuthJWT{
				HmacSecret: "synthetic-e2e-gh-bootstrap-jwt-secret",
				Issuer:     "shiphelm",
			},
			GitHub: config.AuthGitHub{
				Enabled:             true,
				ClientID:            "gh-client-id",
				ClientSecret:        "gh-client-secret",
				RedirectURL:         "https://shiphelm.example.com/api/auth/github/callback",
				FrontendRedirectURL: "/",
				AuthorizeBaseURL:    mockGH.URL,
				TokenBaseURL:        mockGH.URL,
				APIBaseURL:          mockGH.URL,
			},
		},
	}

	ghClient, err := aicpauth.NewGitHubOAuthClient(aicpauth.GitHubOAuthConfig{
		ClientID:         cfg.Auth.GitHub.ClientID,
		ClientSecret:     cfg.Auth.GitHub.ClientSecret,
		RedirectURL:      cfg.Auth.GitHub.RedirectURL,
		AuthorizeBaseURL: mockGH.URL,
		TokenBaseURL:     mockGH.URL,
		APIBaseURL:       mockGH.URL,
	})
	if err != nil {
		t.Fatalf("NewGitHubOAuthClient: %v", err)
	}

	svcCtx := &svc.ServiceContext{
		Config:                  cfg,
		DefaultDB:               db,
		Redis:                   rds,
		AuthCenter:              aicpauth.NewAuthCenter(rds, "shiphelm-gh-boot-e2e", cfg.Auth.AuthCore(), repo.NewAuthUserStore(usersModel)),
		AuthWhitelist:           aicpauth.NewWhiteList(nil),
		OAuthStateStore:         aicpauth.NewRedisOAuthStateStore(rds, "shiphelm-gh-boot-e2e"),
		GitHubOAuthClient:       ghClient,
		UserIdentityRepo:        repo.NewUserIdentityRepository(db),
		SystemAdminBootstrapper: repo.NewSystemAdminBootstrapper(db),
		RoleAssignmentsModel:    sqliteRoleAssignmentsModel{db: db},
		BusinessScopeRepo:       e2eBusinessScopeRepo{allowedSpaceID: "space-1", allowedBusinessID: "biz-1"},
	}
	svcCtx.UsersModel = usersModel

	authMw := middleware.NewAuthMiddleware(svcCtx)
	permMw := middleware.NewPermissionMiddleware(svcCtx)
	protected := func(h http.HandlerFunc) http.HandlerFunc {
		return authMw(permMw(h))
	}

	loginAndCheckAdmin := func(code string) bool {
		t.Helper()
		startRec := httptest.NewRecorder()
		GitHubOAuthLoginHandler(svcCtx)(startRec, httptest.NewRequest(http.MethodGet, "/api/auth/github/login", nil))
		if startRec.Code != http.StatusFound {
			t.Fatalf("start login status=%d", startRec.Code)
		}
		loc, err := url.Parse(startRec.Header().Get("Location"))
		if err != nil {
			t.Fatalf("parse location: %v", err)
		}
		state := loc.Query().Get("state")

		cbRec := httptest.NewRecorder()
		cbReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/auth/github/callback?code=%s&state=%s", code, url.QueryEscape(state)), nil)
		GitHubOAuthCallbackHandler(svcCtx)(cbRec, cbReq)
		if cbRec.Code != http.StatusFound {
			t.Fatalf("callback status=%d body=%s", cbRec.Code, cbRec.Body.String())
		}
		var cookie *http.Cookie
		for _, c := range cbRec.Result().Cookies() {
			if c.Name == "shiphelm_token" {
				cookie = c
			}
		}
		if cookie == nil {
			t.Fatal("missing session cookie")
		}

		meReq := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
		meReq.AddCookie(cookie)
		meRec := httptest.NewRecorder()
		protected(UserMeHandler(svcCtx))(meRec, meReq)
		if meRec.Code != http.StatusOK {
			t.Fatalf("/api/user/me status=%d body=%s", meRec.Code, meRec.Body.String())
		}
		var meResp struct {
			Data struct {
				IsSuperAdmin bool `json:"is_super_admin"`
			} `json:"data"`
		}
		if err := json.Unmarshal(meRec.Body.Bytes(), &meResp); err != nil {
			t.Fatalf("decode /api/user/me: %v", err)
		}
		return meResp.Data.IsSuperAdmin
	}

	// 1. Without SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID, first GitHub user MUST NOT become system admin.
	t.Setenv("SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID", "")
	if loginAndCheckAdmin("code-1001") {
		t.Fatal("first GitHub user must not automatically gain system admin without SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID")
	}

	// 2. With SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID=2002, non-matching user 1001 stays non-admin.
	t.Setenv("SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID", "2002")
	if loginAndCheckAdmin("code-1001") {
		t.Fatal("non-matching GitHub ID 1001 must not gain system admin")
	}

	// 3. Matching GitHub ID 2002 gains system admin on first login, and repeated login stays idempotent.
	if !loginAndCheckAdmin("code-2002") {
		t.Fatal("matching GitHub ID 2002 must gain system admin")
	}
	if !loginAndCheckAdmin("code-2002") {
		t.Fatal("repeated login for matching GitHub ID 2002 must remain system admin")
	}

	var raCount, memberCount int64
	db.Table("role_assignments").Where("role_type = 'SYSTEM_ADMIN' AND deleted_at IS NULL").Count(&raCount)
	db.Table("user_group_members").Where("deleted_at IS NULL").Count(&memberCount)
	if raCount != 1 || memberCount != 1 {
		t.Fatalf("expected 1 SYSTEM_ADMIN role assignment and 1 admin group member, got ra=%d members=%d", raCount, memberCount)
	}
}
