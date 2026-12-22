package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAgentMCPUserAuthMiddlewareAuthenticatesAPICredential(t *testing.T) {
	gormDB, mock, cleanup := newAgentMCPAuthMockDB(t)
	defer cleanup()

	credentialID := "11111111-1111-4111-8111-111111111111"
	secret, _, err := agentcredential.GenerateSecret(credentialID)
	if err != nil {
		t.Fatalf("GenerateSecret() error = %v", err)
	}
	scopesJSON, _ := json.Marshal([]string{agentcredential.ScopeCodriveRead})
	clientsJSON, _ := json.Marshal([]string{"cursor"})
	mock.ExpectQuery(`(?is)select .* from agent_api_credentials AS c join users u on u\.id = c\.user_id .* where c\.id = \$1.*limit \$2`).
		WithArgs(credentialID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "secret_hash", "scopes", "allowed_clients", "status", "expires_at", "deleted_at", "revoked_at", "user_key", "username", "session_user_id", "user_status",
		}).AddRow(
			credentialID,
			"user-1",
			agentcredential.HashSecret(secret),
			[]byte(scopesJSON),
			[]byte(clientsJSON),
			agentcredential.CredentialStatusActive,
			nil,
			nil,
			nil,
			"user-key-1",
			"user-a",
			"user-1",
			"ACTIVE",
		))
	mock.ExpectBegin()
	mock.ExpectExec(`(?is)update "agent_api_credentials" set .*"last_used_at"=.*"updated_at"=.* where id = \$3`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), credentialID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	svcCtx := &svc.ServiceContext{
		Config:     config.Config{},
		DefaultDB:  gormDB,
		AuthCenter: fakeAuthCenter{verifyErr: errors.New("i/o timeout")},
	}
	var gotUserID string
	var gotAuth ctxkey.AgentMCPAuth
	handler := NewAgentMCPUserAuthMiddleware(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
		gotUserID, _ = r.Context().Value(ctxkey.UserIDKey).(string)
		gotAuth, _ = r.Context().Value(ctxkey.AgentMCPAuthKey).(ctxkey.AgentMCPAuth)
		w.WriteHeader(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Cookie", "aicp_token=stale-platform-session")
	req.Header.Set("X-MCP-Client-ID", "cursor")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotUserID != "user-1" {
		t.Fatalf("user id = %q, want user-1", gotUserID)
	}
	if gotAuth.AuthMode != agentcredential.AuthModeAPICredential || gotAuth.CredentialID != credentialID || len(gotAuth.Scopes) != 1 || gotAuth.Scopes[0] != agentcredential.ScopeCodriveRead {
		t.Fatalf("auth = %+v", gotAuth)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentAPICredentialRejectsUnavailableAccount(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status any
	}{
		{"disabled", "DISABLED"},
		{"inactive", "INACTIVE"},
		{"empty", ""},
		{"unknown", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, cleanup := newAgentMCPAuthMockDB(t)
			defer cleanup()
			const id = "44444444-4444-4444-8444-444444444444"
			secret, _, err := agentcredential.GenerateSecret(id)
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("(?is)select .* from agent_api_credentials AS c join users").
				WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "scopes", "status", "user_status"}).
					AddRow(id, "user-1", agentcredential.HashSecret(secret), []byte(`["codrive:read"]`), agentcredential.CredentialStatusActive, tc.status))

			req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
			req.Header.Set("Authorization", "Bearer "+secret)
			rec := httptest.NewRecorder()
			NewAgentMCPUserAuthMiddleware(&svc.ServiceContext{DefaultDB: db})(func(w http.ResponseWriter, _ *http.Request) {
				t.Error("authorization reached handler for an unavailable account")
				w.WriteHeader(http.StatusNoContent)
			})(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("got status %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAgentMCPUserAuthMiddlewareRejectsMalformedAPICredentialWithoutSSO(t *testing.T) {
	gormDB, _, cleanup := newAgentMCPAuthMockDB(t)
	defer cleanup()

	svcCtx := &svc.ServiceContext{
		Config:     config.Config{},
		DefaultDB:  gormDB,
		AuthCenter: fakeAuthCenter{verifyErr: errors.New("i/o timeout")},
	}
	handler := NewAgentMCPUserAuthMiddleware(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
	req.Header.Set("Authorization", "Bearer amcp_not-a-valid-credential")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAgentMCPUserAuthMiddlewareRejectsDisallowedClient(t *testing.T) {
	gormDB, mock, cleanup := newAgentMCPAuthMockDB(t)
	defer cleanup()

	credentialID := "22222222-2222-4222-8222-222222222222"
	secret, _, err := agentcredential.GenerateSecret(credentialID)
	if err != nil {
		t.Fatalf("GenerateSecret() error = %v", err)
	}
	scopesJSON, _ := json.Marshal([]string{agentcredential.ScopeCodriveRead})
	clientsJSON, _ := json.Marshal([]string{"codex"})
	mock.ExpectQuery(`(?is)select .* from agent_api_credentials AS c join users u on u\.id = c\.user_id .* where c\.id = \$1.*limit \$2`).
		WithArgs(credentialID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "secret_hash", "scopes", "allowed_clients", "status", "expires_at", "deleted_at", "revoked_at", "user_key", "username", "session_user_id", "user_status",
		}).AddRow(
			credentialID,
			"user-2",
			agentcredential.HashSecret(secret),
			[]byte(scopesJSON),
			[]byte(clientsJSON),
			agentcredential.CredentialStatusActive,
			nil,
			nil,
			nil,
			"user-key-2",
			"user-b",
			"user-2",
			"ACTIVE",
		))

	svcCtx := &svc.ServiceContext{
		Config:     config.Config{},
		DefaultDB:  gormDB,
		AuthCenter: fakeAuthCenter{verifyErr: errors.New("unauthorized")},
	}
	handler := NewAgentMCPUserAuthMiddleware(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("X-MCP-Client-ID", "cursor")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentMCPUserAuthMiddlewarePreservesPlatformAuthOutageAs503(t *testing.T) {
	gormDB, _, cleanup := newAgentMCPAuthMockDB(t)
	defer cleanup()

	svcCtx := &svc.ServiceContext{
		Config:     config.Config{},
		DefaultDB:  gormDB,
		AuthCenter: fakeAuthCenter{verifyErr: errors.New("i/o timeout")},
	}
	handler := NewAgentMCPUserAuthMiddleware(svcCtx)(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/agent/session", nil)
	req.Header.Set("Authorization", "Bearer platform-session-token")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type fakeAuthCenter struct {
	verifyErr error
}

func (f fakeAuthCenter) Login(context.Context, string, string) (string, error) {
	return "", errors.New("not implemented")
}
func (f fakeAuthCenter) LoginDelegated(context.Context, string, string, time.Duration) (string, error) {
	return "", errors.New("not implemented")
}
func (f fakeAuthCenter) Logout(context.Context, string, string) error { return nil }
func (f fakeAuthCenter) LogoutAll(context.Context, string) error      { return nil }
func (f fakeAuthCenter) VerifyToken(context.Context, string) (string, string, string, error) {
	return "", "", "", f.verifyErr
}
func (f fakeAuthCenter) RefreshSession(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}

var _ auth.Center = fakeAuthCenter{}

func newAgentMCPAuthMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	cleanup := func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
		_ = sqlDB.Close()
	}
	return gormDB, mock, cleanup
}

func TestBugReadCredentialAuthenticationLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name, scopes, status string
		expires, revoked     any
		want                 int
	}{
		{"valid", `["codrive:bug:read"]`, "active", time.Now().Add(time.Hour), nil, 204},
		{"permanent forbidden", `["codrive:bug:read"]`, "active", nil, nil, 401},
		{"expired", `["codrive:bug:read"]`, "active", time.Now().Add(-time.Second), nil, 401},
		{"revoked", `["codrive:bug:read"]`, "revoked", time.Now().Add(time.Hour), time.Now(), 401},
		{"revoked timestamp", `["codrive:bug:read"]`, "active", time.Now().Add(time.Hour), time.Now(), 401},
		{"mixed read", `["codrive:bug:read","codrive:read"]`, "active", time.Now().Add(time.Hour), nil, 401},
		{"mixed write", `["codrive:bug:read","codrive:write"]`, "active", time.Now().Add(time.Hour), nil, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, cleanup := newAgentMCPAuthMockDB(t)
			defer cleanup()
			id := "33333333-3333-4333-8333-333333333333"
			secret, _, _ := agentcredential.GenerateSecret(id)
			mock.ExpectQuery(`(?is)select .* from agent_api_credentials AS c join users`).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "scopes", "allowed_clients", "status", "expires_at", "revoked_at", "user_status"}).AddRow(id, "user-1", agentcredential.HashSecret(secret), []byte(tc.scopes), []byte(`[]`), tc.status, tc.expires, tc.revoked, "ACTIVE"))
			if tc.want == 204 {
				mock.ExpectBegin()
				mock.ExpectExec(`(?is)update "agent_api_credentials"`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			req := httptest.NewRequest("GET", "/api/agent/session", nil)
			req.Header.Set("Authorization", "Bearer "+secret)
			rec := httptest.NewRecorder()
			NewAgentMCPUserAuthMiddleware(&svc.ServiceContext{DefaultDB: db})(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got %d want %d", rec.Code, tc.want)
			}
		})
	}
}
