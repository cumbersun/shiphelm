package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/model"
	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
)

type e2eLogCapture struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *e2eLogCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func (c *e2eLogCapture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// sqliteUsersModel implements model.UsersModel backed by the shared SQLite test DB
// so UserIdentityRepo, AuthUserStore, AuthMiddleware, and UserMeLogic share one users table.
type sqliteUsersModel struct {
	model.UsersModel
	db *gorm.DB
}

type sqliteUserRow struct {
	Id          string         `gorm:"column:id;primaryKey"`
	UserKey     string         `gorm:"column:user_key"`
	Username    string         `gorm:"column:username"`
	AvatarURL   sql.NullString `gorm:"column:avatar_url"`
	Department  sql.NullString `gorm:"column:department"`
	Status      string         `gorm:"column:status"`
	LastLoginAt sql.NullTime   `gorm:"column:last_login_at"`
	CreatedAt   time.Time      `gorm:"column:created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at"`
	DeletedAt   sql.NullTime   `gorm:"column:deleted_at"`
	Extra       string         `gorm:"column:extra"`
}

func (sqliteUserRow) TableName() string { return "users" }

func (r sqliteUserRow) toModel() *model.Users {
	return &model.Users{
		Id:          r.Id,
		UserKey:     r.UserKey,
		Username:    r.Username,
		AvatarURL:   r.AvatarURL,
		Department:  r.Department,
		Status:      r.Status,
		LastLoginAt: r.LastLoginAt,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
		DeletedAt:   r.DeletedAt,
		Extra:       r.Extra,
	}
}

func (m *sqliteUsersModel) FindOne(ctx context.Context, id string) (*model.Users, error) {
	var row sqliteUserRow
	err := m.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return row.toModel(), nil
}

func (m *sqliteUsersModel) FindOneByUserKey(ctx context.Context, userKey string) (*model.Users, error) {
	var row sqliteUserRow
	err := m.db.WithContext(ctx).Where("user_key = ?", userKey).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return row.toModel(), nil
}

func (m *sqliteUsersModel) Insert(ctx context.Context, data *model.Users) (sql.Result, error) {
	row := sqliteUserRow{
		Id:          data.Id,
		UserKey:     data.UserKey,
		Username:    data.Username,
		AvatarURL:   data.AvatarURL,
		Department:  data.Department,
		Status:      data.Status,
		LastLoginAt: data.LastLoginAt,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
		DeletedAt:   data.DeletedAt,
		Extra:       data.Extra,
	}
	if row.Extra == "" {
		row.Extra = "{}"
	}
	if err := m.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, err
	}
	return nil, nil
}

func (m *sqliteUsersModel) Update(ctx context.Context, data *model.Users) error {
	return m.db.WithContext(ctx).Table("users").Where("id = ?", data.Id).Updates(map[string]any{
		"user_key":      data.UserKey,
		"username":      data.Username,
		"avatar_url":    data.AvatarURL,
		"department":    data.Department,
		"status":        data.Status,
		"last_login_at": data.LastLoginAt,
		"updated_at":    time.Now().UTC(),
	}).Error
}

type e2eRoleAssignmentsModel struct{}

func (e2eRoleAssignmentsModel) IsSystemAdmin(context.Context, string) (bool, error) {
	return false, nil
}
func (e2eRoleAssignmentsModel) IsSpaceAdmin(context.Context, string, string) (bool, error) {
	return false, nil
}
func (e2eRoleAssignmentsModel) ListSpaceAdminSpaceIDs(context.Context, string) ([]string, error) {
	return []string{}, nil
}
func (e2eRoleAssignmentsModel) IsSpaceOwner(context.Context, string, string) (bool, error) {
	return false, nil
}

type e2eBusinessScopeRepo struct {
	allowedSpaceID    string
	allowedBusinessID string
}

func (r e2eBusinessScopeRepo) GetAllBusinessIDs(context.Context) ([]string, error) {
	return []string{r.allowedBusinessID}, nil
}
func (r e2eBusinessScopeRepo) GetAllSpaceIDs(context.Context) ([]string, error) {
	return []string{r.allowedSpaceID}, nil
}
func (r e2eBusinessScopeRepo) GetManagedSpaceIDs(context.Context, string) ([]string, error) {
	return nil, nil
}
func (r e2eBusinessScopeRepo) GetBusinessIDsBySpaceIDs(_ context.Context, spaceIDs []string) ([]string, error) {
	for _, id := range spaceIDs {
		if id == r.allowedSpaceID {
			return []string{r.allowedBusinessID}, nil
		}
	}
	return nil, nil
}
func (r e2eBusinessScopeRepo) GetBusinessIDsByUserID(context.Context, string) ([]string, error) {
	return []string{r.allowedBusinessID}, nil
}
func (r e2eBusinessScopeRepo) GetSpaceIDsByBusinessIDs(_ context.Context, businessIDs []string) ([]string, error) {
	for _, id := range businessIDs {
		if id == r.allowedBusinessID {
			return []string{r.allowedSpaceID}, nil
		}
	}
	return nil, nil
}
func (r e2eBusinessScopeRepo) GetDefaultSpaceIDs(context.Context) ([]string, error) {
	return nil, nil
}

type e2eSpaceRepo struct {
	spaces map[string]repo.SpaceRecord
}

func (r e2eSpaceRepo) List(context.Context, repo.SpaceListFilter) ([]repo.SpaceRecord, int64, error) {
	out := make([]repo.SpaceRecord, 0, len(r.spaces))
	for _, s := range r.spaces {
		out = append(out, s)
	}
	return out, int64(len(out)), nil
}
func (r e2eSpaceRepo) Create(context.Context, repo.CreateSpaceInput) (repo.SpaceRecord, error) {
	return repo.SpaceRecord{}, nil
}
func (r e2eSpaceRepo) Get(_ context.Context, id string) (repo.SpaceRecord, error) {
	rec, ok := r.spaces[id]
	if !ok {
		return repo.SpaceRecord{}, repo.ErrSpaceNotFound
	}
	return rec, nil
}
func (r e2eSpaceRepo) ListBusinesses(context.Context, string) ([]repo.SpaceBusinessRecord, error) {
	return []repo.SpaceBusinessRecord{}, nil
}
func (r e2eSpaceRepo) Update(context.Context, repo.UpdateSpaceInput) (repo.SpaceRecord, error) {
	return repo.SpaceRecord{}, nil
}
func (r e2eSpaceRepo) Delete(context.Context, string, string) error { return nil }

func openE2EAuthDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	baseDDL := []string{
		`CREATE TABLE users (
			id TEXT PRIMARY KEY,
			user_key TEXT NOT NULL UNIQUE,
			username TEXT NOT NULL,
			avatar_url TEXT,
			department TEXT,
			status TEXT NOT NULL DEFAULT 'ACTIVE',
			last_login_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_by TEXT,
			updated_by TEXT,
			deleted_at DATETIME,
			extra TEXT NOT NULL DEFAULT '{}'
		)`,
		`CREATE TABLE role_assignments (
			id TEXT PRIMARY KEY,
			user_group_id TEXT,
			role_type TEXT,
			resource_id TEXT,
			deleted_at DATETIME
		)`,
		`CREATE TABLE user_group_members (
			id TEXT PRIMARY KEY,
			user_group_id TEXT,
			user_id TEXT,
			deleted_at DATETIME
		)`,
		`CREATE TABLE roles (
			id TEXT PRIMARY KEY,
			role_key TEXT,
			category TEXT,
			status TEXT,
			deleted_at DATETIME
		)`,
		`CREATE TABLE user_roles (
			id TEXT PRIMARY KEY,
			user_id TEXT,
			role_id TEXT,
			deleted_at DATETIME
		)`,
	}
	for _, stmt := range baseDDL {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("create base table: %v", err)
		}
	}

	// Execute the actual user_identities migration SQL against the test DB.
	migRaw, err := os.ReadFile("../../sql/migrations/20261224_user_identities.sql")
	if err != nil {
		t.Fatalf("read user_identities migration: %v", err)
	}
	migSQL := strings.ReplaceAll(string(migRaw), "public.", "")
	migSQL = strings.ReplaceAll(migSQL, "timestamptz", "DATETIME")
	migSQL = strings.ReplaceAll(migSQL, "DEFAULT gen_random_uuid()", "")
	migSQL = strings.ReplaceAll(migSQL, "DEFAULT now()", "DEFAULT CURRENT_TIMESTAMP")
	if err := db.Exec(migSQL).Error; err != nil {
		t.Fatalf("apply user_identities migration: %v", err)
	}
	return db
}

func TestGitHubOAuthEndToEndSessionIsolationRevocationAndRedaction(t *testing.T) {
	const (
		syntheticClientID     = "shiphelm-test-client-id"
		syntheticClientSecret = "synthetic-client-secret-do-not-log"
		syntheticCode         = "synthetic-oauth-code-abc"
		syntheticAccessToken  = "synthetic-access-token-do-not-log"
		allowedSpaceID        = "11111111-1111-4111-8111-111111111111"
		forbiddenSpaceID      = "22222222-2222-4222-8222-222222222222"
		allowedBusinessID     = "33333333-3333-4333-8333-333333333333"
	)

	var logCap e2eLogCapture
	prevWriter := logx.Reset()
	logx.SetWriter(logx.NewWriter(&logCap))
	t.Cleanup(func() {
		logx.SetWriter(prevWriter)
	})

	var tokenExchangeCalls atomic.Int32
	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			tokenExchangeCalls.Add(1)
			if err := r.ParseForm(); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.Form.Get("client_id") != syntheticClientID || r.Form.Get("client_secret") != syntheticClientSecret {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Form.Get("code") != syntheticCode {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{
					"error":             "bad_verification_code",
					"error_description": "invalid code with echoed " + syntheticClientSecret,
				})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"access_token": syntheticAccessToken,
				"token_type":   "bearer",
				"scope":        "read:user,user:email",
			})
		case "/user":
			if r.Header.Get("Authorization") != "Bearer "+syntheticAccessToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         2048,
				"login":      "octocat",
				"name":       "Octo Cat",
				"email":      "octocat@example.com",
				"avatar_url": "https://avatars.example.com/u/2048",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGH.Close()

	mr := miniredis.RunT(t)
	rds := redis.MustNewRedis(redis.RedisConf{Host: mr.Addr(), Type: "node"})
	db := openE2EAuthDB(t)
	usersModel := &sqliteUsersModel{db: db}

	cfg := config.Config{
		Profile: config.ProfileOSS,
		Auth: config.AuthConfig{
			CookieName:          "shiphelm_token",
			CookieSecure:        true,
			CookieSameSite:      "Lax",
			TTLSeconds:          3600,
			CookieMaxAgeSeconds: 3600,
			JWT: config.AuthJWT{
				HmacSecret: "synthetic-jwt-hmac-secret-at-least-32-bytes",
				Issuer:     "shiphelm",
			},
			PermissionWhiteList: []config.AuthAPI{
				{Path: "/*", Method: "GET"},
			},
			GitHub: config.AuthGitHub{
				Enabled:             true,
				ClientID:            syntheticClientID,
				ClientSecret:        syntheticClientSecret,
				RedirectURL:         "https://shiphelm.example.com/api/auth/github/callback",
				FrontendRedirectURL: "/workbench",
				AuthorizeBaseURL:    mockGH.URL,
				TokenBaseURL:        mockGH.URL,
				APIBaseURL:          mockGH.URL,
				StateTTLSeconds:     300,
				TimeoutSeconds:      5,
			},
		},
	}

	ghClient, err := aicpauth.NewGitHubOAuthClient(aicpauth.GitHubOAuthConfig{
		ClientID:         cfg.Auth.GitHub.ClientID,
		ClientSecret:     cfg.Auth.GitHub.ClientSecret,
		RedirectURL:      cfg.Auth.GitHub.RedirectURL,
		AuthorizeBaseURL: cfg.Auth.GitHub.AuthorizeBaseURL,
		TokenBaseURL:     cfg.Auth.GitHub.TokenBaseURL,
		APIBaseURL:       cfg.Auth.GitHub.APIBaseURL,
		Timeout:          cfg.Auth.GitHub.EffectiveTimeout(),
	})
	if err != nil {
		t.Fatalf("NewGitHubOAuthClient: %v", err)
	}

	now := time.Now().UTC()
	svcCtx := &svc.ServiceContext{
		Config:               cfg,
		DefaultDB:            db,
		Redis:                rds,
		RoleAssignmentsModel: e2eRoleAssignmentsModel{},
		BusinessScopeRepo: e2eBusinessScopeRepo{
			allowedSpaceID:    allowedSpaceID,
			allowedBusinessID: allowedBusinessID,
		},
		SpaceRepo: e2eSpaceRepo{
			spaces: map[string]repo.SpaceRecord{
				allowedSpaceID:   {ID: allowedSpaceID, Name: "Allowed Space", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
				forbiddenSpaceID: {ID: forbiddenSpaceID, Name: "Forbidden Space", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now},
			},
		},
		UserIdentityRepo:  repo.NewUserIdentityRepository(db),
		OAuthStateStore:   aicpauth.NewRedisOAuthStateStore(rds, "shiphelm-e2e"),
		GitHubOAuthClient: ghClient,
		AuthCenter:        aicpauth.NewAuthCenter(rds, "shiphelm-e2e", cfg.Auth.AuthCore(), repo.NewAuthUserStore(usersModel)),
		AuthWhitelist:     aicpauth.NewWhiteList(cfg.Auth.AuthCore().APIWhiteList),
	}
	svcCtx.UsersModel = usersModel

	authMw := middleware.NewAuthMiddleware(svcCtx)
	permMw := middleware.NewPermissionMiddleware(svcCtx)
	protected := func(h http.HandlerFunc) http.HandlerFunc {
		return authMw(permMw(h))
	}

	var issuedTokens []string

	// Helper: complete a full login -> callback handshake and return session cookie.
	doGitHubLogin := func(returnTo string) *http.Cookie {
		t.Helper()
		loginURL := "/api/auth/github/login"
		if returnTo != "" {
			loginURL += "?return_to=" + url.QueryEscape(returnTo)
		}
		loginRec := httptest.NewRecorder()
		GitHubOAuthLoginHandler(svcCtx)(loginRec, httptest.NewRequest(http.MethodGet, loginURL, nil))
		if loginRec.Code != http.StatusFound {
			t.Fatalf("login status=%d body=%s", loginRec.Code, loginRec.Body.String())
		}
		loc, err := url.Parse(loginRec.Header().Get("Location"))
		if err != nil {
			t.Fatalf("parse login Location: %v", err)
		}
		state := loc.Query().Get("state")
		if state == "" {
			t.Fatalf("missing state in Location %q", loginRec.Header().Get("Location"))
		}

		cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?code="+syntheticCode+"&state="+url.QueryEscape(state), nil)
		cbRec := httptest.NewRecorder()
		GitHubOAuthCallbackHandler(svcCtx)(cbRec, cbReq)
		if cbRec.Code != http.StatusFound {
			t.Fatalf("callback status=%d body=%s", cbRec.Code, cbRec.Body.String())
		}
		wantLoc := returnTo
		if wantLoc == "" {
			wantLoc = "/workbench"
		}
		if gotLoc := cbRec.Header().Get("Location"); gotLoc != wantLoc {
			t.Fatalf("callback redirect=%q want %q", gotLoc, wantLoc)
		}
		var sessionCookie *http.Cookie
		for _, c := range cbRec.Result().Cookies() {
			if c.Name == "shiphelm_token" {
				sessionCookie = c
			}
		}
		if sessionCookie == nil || sessionCookie.Value == "" {
			t.Fatal("expected shiphelm_token cookie to be set")
		}
		if !sessionCookie.HttpOnly || !sessionCookie.Secure || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" || sessionCookie.MaxAge <= 0 {
			t.Fatalf("cookie security flags mismatch: %+v", sessionCookie)
		}
		issuedTokens = append(issuedTokens, sessionCookie.Value)
		return sessionCookie
	}

	// 1. Capability discovery: GET /api/auth/providers (unauthenticated).
	provRec := httptest.NewRecorder()
	AuthProvidersHandler(svcCtx)(provRec, httptest.NewRequest(http.MethodGet, "/api/auth/providers", nil))
	if provRec.Code != http.StatusOK {
		t.Fatalf("providers status=%d body=%s", provRec.Code, provRec.Body.String())
	}
	if strings.Contains(provRec.Body.String(), syntheticClientSecret) {
		t.Fatal("providers response leaked client_secret")
	}
	var provEnv struct {
		Code int `json:"code"`
		Data struct {
			GitHub struct {
				Enabled  bool   `json:"enabled"`
				LoginURL string `json:"login_url"`
			} `json:"github"`
			Local struct {
				Enabled bool `json:"enabled"`
			} `json:"local"`
			SSO struct {
				Enabled bool `json:"enabled"`
			} `json:"sso"`
		} `json:"data"`
	}
	if err := json.Unmarshal(provRec.Body.Bytes(), &provEnv); err != nil {
		t.Fatalf("decode providers: %v", err)
	}
	if !provEnv.Data.GitHub.Enabled || provEnv.Data.GitHub.LoginURL != "/api/auth/github/login" {
		t.Fatalf("unexpected github provider payload: %+v", provEnv.Data.GitHub)
	}
	if provEnv.Data.Local.Enabled || provEnv.Data.SSO.Enabled {
		t.Fatalf("expected local=false and sso=false, got %+v", provEnv.Data)
	}

	// 2. CSRF negative tests: missing state, missing code, forged state, provider error.
	for _, tc := range []struct {
		name       string
		query      string
		wantStatus int
	}{
		{"missing_state", "code=" + syntheticCode, http.StatusBadRequest},
		{"missing_code", "state=forged-state", http.StatusBadRequest},
		{"forged_state", "code=" + syntheticCode + "&state=forged-state", http.StatusUnauthorized},
		{"provider_denied", "error=access_denied", http.StatusUnauthorized},
	} {
		rec := httptest.NewRecorder()
		GitHubOAuthCallbackHandler(svcCtx)(rec, httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?"+tc.query, nil))
		if rec.Code != tc.wantStatus {
			t.Fatalf("%s: status=%d want %d body=%s", tc.name, rec.Code, tc.wantStatus, rec.Body.String())
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Fatalf("%s: must not issue session cookie on rejected callback", tc.name)
		}
	}
	if tokenExchangeCalls.Load() != 0 {
		t.Fatalf("rejected callbacks must not call GitHub token exchange, got %d calls", tokenExchangeCalls.Load())
	}

	// 3. Valid login -> callback -> CSRF state replay rejected.
	loginRec := httptest.NewRecorder()
	GitHubOAuthLoginHandler(svcCtx)(loginRec, httptest.NewRequest(http.MethodGet, "/api/auth/github/login?return_to=/spaces/"+allowedSpaceID, nil))
	if loginRec.Code != http.StatusFound {
		t.Fatalf("login status=%d", loginRec.Code)
	}
	loginLoc, _ := url.Parse(loginRec.Header().Get("Location"))
	firstState := loginLoc.Query().Get("state")

	cb1 := httptest.NewRecorder()
	GitHubOAuthCallbackHandler(svcCtx)(cb1, httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?code="+syntheticCode+"&state="+url.QueryEscape(firstState), nil))
	if cb1.Code != http.StatusFound {
		t.Fatalf("callback1 status=%d body=%s", cb1.Code, cb1.Body.String())
	}
	var cookie1 *http.Cookie
	for _, c := range cb1.Result().Cookies() {
		if c.Name == "shiphelm_token" {
			cookie1 = c
		}
	}
	if cookie1 == nil {
		t.Fatal("missing session cookie on callback1")
	}
	issuedTokens = append(issuedTokens, cookie1.Value)

	// Replay the exact same state -> must be rejected with 401 and no cookie, without calling GitHub again.
	callsBeforeReplay := tokenExchangeCalls.Load()
	replayRec := httptest.NewRecorder()
	GitHubOAuthCallbackHandler(svcCtx)(replayRec, httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?code="+syntheticCode+"&state="+url.QueryEscape(firstState), nil))
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("replay status=%d want 401 body=%s", replayRec.Code, replayRec.Body.String())
	}
	if len(replayRec.Result().Cookies()) != 0 {
		t.Fatal("replay callback must not set session cookie")
	}
	if tokenExchangeCalls.Load() != callsBeforeReplay {
		t.Fatal("replay callback must not invoke GitHub token exchange")
	}

	// 4. Authenticated /api/user/me succeeds with issued Cookie.
	meReq := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
	meReq.AddCookie(cookie1)
	meRec := httptest.NewRecorder()
	protected(UserMeHandler(svcCtx))(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("/api/user/me status=%d body=%s", meRec.Code, meRec.Body.String())
	}
	var meEnv struct {
		Data struct {
			UserID   string `json:"userId"`
			UserKey  string `json:"user_key"`
			Username string `json:"username"`
		} `json:"data"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &meEnv); err != nil {
		t.Fatalf("decode /api/user/me: %v", err)
	}
	if meEnv.Data.UserID == "" || meEnv.Data.UserKey != "github:2048" || meEnv.Data.Username != "octocat" {
		t.Fatalf("unexpected /api/user/me payload: %+v", meEnv.Data)
	}

	// 5. Identity spoofing header (X-User-Id != authenticated user) rejected with 403.
	spoofReq := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
	spoofReq.AddCookie(cookie1)
	spoofReq.Header.Set("X-User-Id", "spoofed-other-user")
	spoofRec := httptest.NewRecorder()
	protected(UserMeHandler(svcCtx))(spoofRec, spoofReq)
	if spoofRec.Code != http.StatusForbidden {
		t.Fatalf("identity spoof status=%d want 403 body=%s", spoofRec.Code, spoofRec.Body.String())
	}

	// 6. Space isolation: authorized space returns 200; unauthorized cross-space request returns 403.
	okSpaceReq := httptest.NewRequest(http.MethodGet, "/api/spaces/"+allowedSpaceID+"?space_id="+allowedSpaceID, nil)
	okSpaceReq = pathvar.WithVars(okSpaceReq, map[string]string{"id": allowedSpaceID})
	okSpaceReq.AddCookie(cookie1)
	okSpaceRec := httptest.NewRecorder()
	protected(GetSpaceHandler(svcCtx))(okSpaceRec, okSpaceReq)
	if okSpaceRec.Code != http.StatusOK {
		t.Fatalf("authorized space status=%d want 200 body=%s", okSpaceRec.Code, okSpaceRec.Body.String())
	}

	denySpaceReq := httptest.NewRequest(http.MethodGet, "/api/spaces/"+forbiddenSpaceID+"?space_id="+forbiddenSpaceID, nil)
	denySpaceReq = pathvar.WithVars(denySpaceReq, map[string]string{"id": forbiddenSpaceID})
	denySpaceReq.AddCookie(cookie1)
	denySpaceRec := httptest.NewRecorder()
	protected(GetSpaceHandler(svcCtx))(denySpaceRec, denySpaceReq)
	if denySpaceRec.Code != http.StatusForbidden {
		t.Fatalf("cross-space request status=%d want 403 body=%s", denySpaceRec.Code, denySpaceRec.Body.String())
	}

	// Also verify business-layer callerMayReadSpace denies cross-space even without space_id query param.
	denySpaceDirectReq := httptest.NewRequest(http.MethodGet, "/api/spaces/"+forbiddenSpaceID, nil)
	denySpaceDirectReq = pathvar.WithVars(denySpaceDirectReq, map[string]string{"id": forbiddenSpaceID})
	denySpaceDirectReq.AddCookie(cookie1)
	denySpaceDirectRec := httptest.NewRecorder()
	protected(GetSpaceHandler(svcCtx))(denySpaceDirectRec, denySpaceDirectReq)
	if denySpaceDirectRec.Code != http.StatusForbidden {
		t.Fatalf("cross-space direct GetSpace status=%d want 403 body=%s", denySpaceDirectRec.Code, denySpaceDirectRec.Body.String())
	}

	// 7. Single-session revocation via POST /api/auth/logout -> cookie1 returns 401.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutReq.AddCookie(cookie1)
	logoutRec := httptest.NewRecorder()
	protected(LogoutHandler(svcCtx))(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("logout status=%d body=%s", logoutRec.Code, logoutRec.Body.String())
	}

	afterLogoutReq := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
	afterLogoutReq.AddCookie(cookie1)
	afterLogoutRec := httptest.NewRecorder()
	protected(UserMeHandler(svcCtx))(afterLogoutRec, afterLogoutReq)
	if afterLogoutRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked cookie after logout status=%d want 401", afterLogoutRec.Code)
	}

	// 8. Multi-session revocation via POST /api/auth/logout-all -> both sessions return 401.
	cookieA := doGitHubLogin("/workbench")
	cookieB := doGitHubLogin("/spaces")

	// Repeat logins must reuse the single user and user_identities row.
	var userCount, identityCount int64
	if err := db.Table("users").Count(&userCount).Error; err != nil || userCount != 1 {
		t.Fatalf("expected 1 user row after repeat logins, got count=%d err=%v", userCount, err)
	}
	if err := db.Table("user_identities").Count(&identityCount).Error; err != nil || identityCount != 1 {
		t.Fatalf("expected 1 user_identities row after repeat logins, got count=%d err=%v", identityCount, err)
	}

	for name, c := range map[string]*http.Cookie{"cookieA": cookieA, "cookieB": cookieB} {
		req := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		protected(UserMeHandler(svcCtx))(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s before logout-all status=%d want 200", name, rec.Code)
		}
	}

	logoutAllReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout-all", nil)
	logoutAllReq.AddCookie(cookieA)
	logoutAllRec := httptest.NewRecorder()
	protected(LogoutAllHandler(svcCtx))(logoutAllRec, logoutAllReq)
	if logoutAllRec.Code != http.StatusOK {
		t.Fatalf("logout-all status=%d body=%s", logoutAllRec.Code, logoutAllRec.Body.String())
	}

	for name, c := range map[string]*http.Cookie{"cookieA": cookieA, "cookieB": cookieB} {
		req := httptest.NewRequest(http.MethodGet, "/api/user/me", nil)
		req.AddCookie(c)
		rec := httptest.NewRecorder()
		protected(UserMeHandler(svcCtx))(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s after logout-all status=%d want 401", name, rec.Code)
		}
	}

	// 9. Trigger a failed token exchange echoing client_secret and verify zero secret leakage in logs.
	failLoginRec := httptest.NewRecorder()
	GitHubOAuthLoginHandler(svcCtx)(failLoginRec, httptest.NewRequest(http.MethodGet, "/api/auth/github/login", nil))
	failLoc, _ := url.Parse(failLoginRec.Header().Get("Location"))
	failState := failLoc.Query().Get("state")
	failCbRec := httptest.NewRecorder()
	GitHubOAuthCallbackHandler(svcCtx)(failCbRec, httptest.NewRequest(http.MethodGet, "/api/auth/github/callback?code=bad-code&state="+url.QueryEscape(failState), nil))
	if failCbRec.Code != http.StatusUnauthorized {
		t.Fatalf("bad-code callback status=%d want 401", failCbRec.Code)
	}

	capturedLogs := logCap.String() + "\n" + failCbRec.Body.String()
	forbiddenSecrets := append([]string{syntheticClientSecret, syntheticCode, syntheticAccessToken}, issuedTokens...)
	for _, secret := range forbiddenSecrets {
		if strings.Contains(capturedLogs, secret) {
			t.Fatalf("captured logs or error response leaked sensitive credential %q", secret)
		}
	}
}
