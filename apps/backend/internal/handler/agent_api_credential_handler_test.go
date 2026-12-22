package handler

import (
	"context"
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCreateAgentAPICredentialHandlerDefaultsEmptyScopesToReadOnly(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	expectPersonalCreate(mock, 0, nil)

	body := `{"name":"Codex"}`
	req := httptest.NewRequest(http.MethodPost, "/api/agent/api-credentials", strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"scopes":["codrive:read"]`) {
		t.Fatalf("empty scopes must default to read-only, body=%s", rec.Body.String())
	}
}

func TestCreateAgentAPICredentialHandlerRejectsUnknownScopes(t *testing.T) {
	gormDB, _, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()

	body := `{"name":"Bad scopes","scopes":["codrive:reaad"]}`
	req := httptest.NewRequest(http.MethodPost, "/api/agent/api-credentials", strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"VALIDATION_FAILED"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestListAgentAPICredentialsHandlerDecodesJSONColumns(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	now := time.Now().UTC()

	expectCredentialListQuery(mock, "user-1", now, credentialQueryOptions{})

	req := httptest.NewRequest(http.MethodGet, "/api/agent/api-credentials", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	ListAgentAPICredentialsHandler(&svc.ServiceContext{DefaultDB: gormDB}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"allowed_clients":["cursor"]`) || !strings.Contains(rec.Body.String(), `"scopes":["codrive:read"]`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestDisableAgentAPICredentialHandlerReturnsUpdatedCredential(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	now := time.Now().UTC()
	credentialID := "11111111-1111-4111-8111-111111111111"

	mock.ExpectBegin()
	mock.ExpectExec(`(?is)update "agent_api_credentials" set .*"status"=.*"updated_at"=.* where \(?id = \$3 and user_id = \$4 and deleted_at is null`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	expectCredentialListQuery(mock, "user-1", now, credentialQueryOptions{id: credentialID, status: agentcredential.CredentialStatusDisabled})

	req := httptest.NewRequest(http.MethodPost, "/api/agent/api-credentials/11111111-1111-4111-8111-111111111111/disable", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	req = pathvar.WithVars(req, map[string]string{"id": credentialID})
	rec := httptest.NewRecorder()

	DisableAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"disabled"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRotateAgentAPICredentialHandlerReturnsNewSecret(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	now := time.Now().UTC()
	credentialID := "11111111-1111-4111-8111-111111111111"

	mock.ExpectBegin()
	mock.ExpectExec(`(?is)update "agent_api_credentials" set .* where \(?id = \$7 and user_id = \$8 and deleted_at is null`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	expectCredentialListQuery(mock, "user-1", now, credentialQueryOptions{id: credentialID, status: agentcredential.CredentialStatusActive})

	req := httptest.NewRequest(http.MethodPost, "/api/agent/api-credentials/11111111-1111-4111-8111-111111111111/rotate", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	req = pathvar.WithVars(req, map[string]string{"id": credentialID})
	rec := httptest.NewRecorder()

	RotateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"active"`) || !strings.Contains(rec.Body.String(), `"secret":"amcp_`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestDeleteAgentAPICredentialHandlerReturnsRevokedSummary(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	credentialID := "11111111-1111-4111-8111-111111111111"

	mock.ExpectBegin()
	mock.ExpectExec(`(?is)update "agent_api_credentials" set .* where \(?id = \$5 and user_id = \$6 and deleted_at is null`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	req := httptest.NewRequest(http.MethodDelete, "/api/agent/api-credentials/11111111-1111-4111-8111-111111111111", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	req = pathvar.WithVars(req, map[string]string{"id": credentialID})
	rec := httptest.NewRecorder()

	DeleteAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"`+credentialID+`"`) || !strings.Contains(rec.Body.String(), `"status":"revoked"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

type credentialQueryOptions struct {
	id     string
	status string
}

func expectCredentialListQuery(mock sqlmock.Sqlmock, userID string, now time.Time, options credentialQueryOptions) {
	query := `(?is)select id, user_id, name, secret_prefix, scopes, allowed_clients, status, expires_at, last_used_at, created_by, revoked_at, created_at, updated_at, deleted_at from .*agent_api_credentials.* where .*user_id = \$1`
	args := []driver.Value{userID}
	next := 2
	query += `.*deleted_at is null.*NOT \(scopes @>`
	if options.id != "" {
		query += fmt.Sprintf(`.*id in \(\$%d\)`, next)
		args = append(args, options.id)
		query += fmt.Sprintf(`.* order by created_at desc limit \$%d`, next+1)
	} else {
		query += fmt.Sprintf(`.* order by created_at desc limit \$%d`, next)
	}
	args = append(args, 100)
	status := options.status
	if status == "" {
		status = agentcredential.CredentialStatusActive
	}
	mock.ExpectQuery(query).
		WithArgs(args...).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "name", "secret_prefix", "scopes", "allowed_clients", "status", "expires_at", "last_used_at", "created_by", "revoked_at", "created_at", "updated_at", "deleted_at",
		}).AddRow(
			firstNonEmpty(options.id, "cred-1"),
			userID,
			"Cursor readonly",
			"amcp_abc",
			[]byte(`["codrive:read"]`),
			[]byte(`["cursor"]`),
			status,
			nil,
			nil,
			userID,
			nil,
			now,
			now,
			nil,
		))
}

func firstNonEmpty(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func newAgentCredentialHandlerMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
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
