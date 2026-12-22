package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/agentcredential"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newMulticaCredentialMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	return db, mock
}

func expectLockedMulticaIntegration(mock sqlmock.Sqlmock, userID string, row *sqlmock.Rows) {
	mock.ExpectQuery(`(?is)SELECT .*aicp_mcp_credential_id.* FROM "user_integration_credentials" WHERE .*user_id.*provider.*endpoint_profile.*LIMIT.*FOR UPDATE`).
		WithArgs(userID, MulticaProvider, "zading-dev", 1).
		WillReturnRows(row)
}

func TestManagedMulticaMCPCredentialReusesTokenStoredOnIntegrationBinding(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	credentialID := "11111111-1111-4111-8111-111111111111"
	userID := "22222222-2222-4222-8222-222222222222"
	secret, _, err := agentcredential.GenerateSecret(credentialID)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	expectLockedMulticaIntegration(mock, userID, sqlmock.NewRows([]string{"user_id", "aicp_mcp_credential_id", "aicp_mcp_credential_name", "aicp_mcp_credential_user_id", "aicp_mcp_credential"}).
		AddRow(userID, credentialID, multicaMCPTokenName, userID, secret))
	mock.ExpectQuery(`(?is)SELECT .* FROM "agent_api_credentials" WHERE .*id.*user_id.*name.*deleted_at.*LIMIT`).
		WithArgs(credentialID, userID, multicaMCPTokenName, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "status", "expires_at"}).
			AddRow(credentialID, userID, agentcredential.HashSecret(secret), agentcredential.CredentialStatusActive, nil))
	mock.ExpectCommit()

	credential, err := newDBMulticaMCPCredentialStore(db, "zading-dev").GetOrCreate(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetOrCreate: %v", err)
	}
	if credential.CredentialID != credentialID || credential.UserID != userID || credential.Secret != secret {
		t.Fatalf("credential=%+v", credential)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestManagedMulticaMCPCredentialCreatesAndStoresTokenWhenBindingHasNone(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	userID := "22222222-2222-4222-8222-222222222222"
	mock.ExpectBegin()
	expectLockedMulticaIntegration(mock, userID, sqlmock.NewRows([]string{"user_id", "aicp_mcp_credential_id", "aicp_mcp_credential_name", "aicp_mcp_credential_user_id", "aicp_mcp_credential"}).
		AddRow(userID, nil, nil, nil, nil))
	mock.ExpectQuery(`(?is)SELECT .* FROM "agent_api_credentials" WHERE .*user_id.*name.*deleted_at.*ORDER BY created_at DESC.*LIMIT`).
		WithArgs(userID, multicaMCPTokenName, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "status", "expires_at"}))
	mock.ExpectExec(`(?is)INSERT INTO agent_api_credentials`).
		WithArgs(
			sqlmock.AnyArg(),
			userID,
			multicaMCPTokenName,
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
			`["codrive:read","codrive:write"]`,
			`[]`,
			agentcredential.CredentialStatusActive,
			userID,
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?is)UPDATE "user_integration_credentials" SET .*aicp_mcp_credential.*aicp_mcp_credential_id.* WHERE .*user_id.*provider.*endpoint_profile`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	credential, err := newDBMulticaMCPCredentialStore(db, "zading-dev").GetOrCreate(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetOrCreate: %v", err)
	}
	if credential.UserID != userID || !strings.HasPrefix(credential.Secret, "amcp_") || credential.CredentialID == "" {
		t.Fatalf("credential=%+v", credential)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestManagedMulticaMCPAuthenticationRejectsDisabledToken(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	credentialID := "11111111-1111-4111-8111-111111111111"
	userID := "22222222-2222-4222-8222-222222222222"
	secret, _, err := agentcredential.GenerateSecret(credentialID)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?is)SELECT .* FROM agent_api_credentials AS c JOIN users u ON u\.id = c\.user_id .* WHERE .*c\.id.*c\.name.*c\.deleted_at.*LIMIT`).
		WithArgs(credentialID, multicaMCPTokenName, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "scopes", "allowed_clients", "status", "expires_at"}).
			AddRow(credentialID, userID, agentcredential.HashSecret(secret), []byte(`["codrive:read","codrive:write"]`), []byte(`[]`), agentcredential.CredentialStatusDisabled, time.Now().Add(time.Hour)))

	_, err = newDBMulticaMCPCredentialStore(db, "zading-dev").Authenticate(context.Background(), secret)
	if err != ErrMulticaMCPUnauthorized {
		t.Fatalf("Authenticate error=%v", err)
	}
}

func TestManagedMulticaMCPAuthenticationUsesAgentCredentialContract(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	credentialID := "11111111-1111-4111-8111-111111111111"
	userID := "22222222-2222-4222-8222-222222222222"
	secret, _, err := agentcredential.GenerateSecret(credentialID)
	if err != nil {
		t.Fatal(err)
	}
	scopes, _ := json.Marshal([]string{agentcredential.ScopeCodriveRead, agentcredential.ScopeCodriveWrite})
	allowedClients, _ := json.Marshal([]string{})
	mock.ExpectQuery(`(?is)SELECT .* FROM agent_api_credentials AS c JOIN users u ON u\.id = c\.user_id .* WHERE .*c\.id.*c\.name.*c\.deleted_at.*LIMIT`).
		WithArgs(credentialID, multicaMCPTokenName, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "scopes", "allowed_clients", "status", "expires_at"}).
			AddRow(credentialID, userID, agentcredential.HashSecret(secret), scopes, allowedClients, agentcredential.CredentialStatusActive, nil))
	mock.ExpectExec(`(?is)UPDATE "agent_api_credentials" SET .*last_used_at.*updated_at.* WHERE id =`).
		WillReturnResult(sqlmock.NewResult(0, 1))

	identity, err := newDBMulticaMCPCredentialStore(db, "zading-dev").Authenticate(context.Background(), secret)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if identity.CredentialID != credentialID || identity.UserID != userID {
		t.Fatalf("identity=%+v", identity)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestManagedMulticaMCPAuthenticationRejectsReadOnlyCredential(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	credentialID := "11111111-1111-4111-8111-111111111111"
	userID := "22222222-2222-4222-8222-222222222222"
	secret, _, err := agentcredential.GenerateSecret(credentialID)
	if err != nil {
		t.Fatal(err)
	}
	scopes, _ := json.Marshal([]string{agentcredential.ScopeCodriveRead})
	allowedClients, _ := json.Marshal([]string{})
	mock.ExpectQuery(`(?is)SELECT .* FROM agent_api_credentials AS c JOIN users u ON u\.id = c\.user_id .* WHERE .*c\.id.*c\.name.*c\.deleted_at.*LIMIT`).
		WithArgs(credentialID, multicaMCPTokenName, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "scopes", "allowed_clients", "status", "expires_at"}).
			AddRow(credentialID, userID, agentcredential.HashSecret(secret), scopes, allowedClients, agentcredential.CredentialStatusActive, nil))

	_, err = newDBMulticaMCPCredentialStore(db, "zading-dev").Authenticate(context.Background(), secret)
	if !errors.Is(err, ErrMulticaMCPUnauthorized) {
		t.Fatalf("Authenticate error=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestManagedMulticaMCPAuthenticationRejectsClientRestrictedCredential(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	credentialID := "11111111-1111-4111-8111-111111111111"
	userID := "22222222-2222-4222-8222-222222222222"
	secret, _, err := agentcredential.GenerateSecret(credentialID)
	if err != nil {
		t.Fatal(err)
	}
	scopes, _ := json.Marshal([]string{agentcredential.ScopeCodriveRead, agentcredential.ScopeCodriveWrite})
	allowedClients, _ := json.Marshal([]string{"cursor"})
	mock.ExpectQuery(`(?is)SELECT .* FROM agent_api_credentials AS c JOIN users u ON u\.id = c\.user_id .* WHERE .*c\.id.*c\.name.*c\.deleted_at.*LIMIT`).
		WithArgs(credentialID, multicaMCPTokenName, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "scopes", "allowed_clients", "status", "expires_at"}).
			AddRow(credentialID, userID, agentcredential.HashSecret(secret), scopes, allowedClients, agentcredential.CredentialStatusActive, nil))

	_, err = newDBMulticaMCPCredentialStore(db, "zading-dev").Authenticate(context.Background(), secret)
	if !errors.Is(err, ErrMulticaMCPUnauthorized) {
		t.Fatalf("Authenticate error=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestManagedMulticaMCPCredentialReactivatesLinkedCredentialAndStoresNewSecret(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	credentialID := "11111111-1111-4111-8111-111111111111"
	userID := "22222222-2222-4222-8222-222222222222"
	mock.ExpectBegin()
	expectLockedMulticaIntegration(mock, userID, sqlmock.NewRows([]string{"user_id", "aicp_mcp_credential_id", "aicp_mcp_credential_name", "aicp_mcp_credential_user_id", "aicp_mcp_credential"}).
		AddRow(userID, credentialID, multicaMCPTokenName, userID, nil))
	mock.ExpectQuery(`(?is)SELECT .* FROM "agent_api_credentials" WHERE .*id.*user_id.*name.*deleted_at.*LIMIT`).
		WithArgs(credentialID, userID, multicaMCPTokenName, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "secret_hash", "status", "expires_at"}).
			AddRow(credentialID, userID, "old-hash", agentcredential.CredentialStatusDisabled, nil))
	mock.ExpectExec(`(?is)UPDATE "agent_api_credentials" SET .*secret_hash.*status.* WHERE .*id.*user_id.*name.*deleted_at`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?is)UPDATE "user_integration_credentials" SET .*aicp_mcp_credential.*aicp_mcp_credential_id.* WHERE .*user_id.*provider.*endpoint_profile`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	credential, err := newDBMulticaMCPCredentialStore(db, "zading-dev").GetOrCreate(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetOrCreate: %v", err)
	}
	if credential.CredentialID != credentialID || agentcredential.ParseCredentialID(credential.Secret) != credentialID {
		t.Fatalf("credential ID and secret must retain linked row ID: %+v", credential)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
