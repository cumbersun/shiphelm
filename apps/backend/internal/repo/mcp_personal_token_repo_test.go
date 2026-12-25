package repo

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/mcptoken"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newMCPTokenRepoMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("gorm.Open() error = %v", err)
	}
	return gormDB, mock, func() { _ = sqlDB.Close() }
}

func TestMCPPersonalTokenRepoCreateAndList(t *testing.T) {
	db, mock, cleanup := newMCPTokenRepoMockDB(t)
	defer cleanup()

	r := NewMCPPersonalTokenRepository(db)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	exp := now.AddDate(0, 0, 90)
	tokenID := "11111111-1111-4111-8111-111111111111"
	_, prefix, hash, err := mcptoken.Generate(tokenID)
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT count\(\*\) FROM "mcp_personal_tokens" WHERE user_id = \$1 AND status = \$2 AND revoked_at IS NULL`).
		WithArgs("user-1", mcptoken.StatusActive).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`INSERT INTO mcp_personal_tokens`).
		WithArgs(tokenID, "user-1", "Cursor", hash, prefix, `["space-a"]`, mcptoken.StatusActive, nil, &exp, now, now).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err = r.Create(context.Background(), &MCPPersonalTokenRecord{
		ID:          tokenID,
		UserID:      "user-1",
		Name:        "Cursor",
		TokenHash:   hash,
		TokenPrefix: prefix,
		SpaceIDs:    []string{"space-a"},
		Status:      mcptoken.StatusActive,
		ExpiresAt:   &exp,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	rows := sqlmock.NewRows([]string{
		"id", "user_id", "name", "token_hash", "token_prefix", "space_ids",
		"status", "rotated_from_id", "expires_at", "revoked_at", "last_used_at", "created_at", "updated_at",
	}).AddRow(tokenID, "user-1", "Cursor", hash, prefix, []byte(`["space-a"]`), mcptoken.StatusActive, sql.NullString{}, exp, nil, nil, now, now)
	mock.ExpectQuery(`SELECT id, user_id, name, token_hash, token_prefix, space_ids, status, rotated_from_id, expires_at, revoked_at, last_used_at, created_at, updated_at FROM "mcp_personal_tokens" WHERE user_id = \$1 ORDER BY created_at DESC LIMIT \$2`).
		WithArgs("user-1", 100).
		WillReturnRows(rows)

	items, err := r.ListByUser(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("ListByUser() error = %v", err)
	}
	if len(items) != 1 || items[0].ID != tokenID || items[0].TokenPrefix != prefix || len(items[0].SpaceIDs) != 1 || items[0].SpaceIDs[0] != "space-a" {
		t.Fatalf("unexpected items: %#v", items)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMCPPersonalTokenRepoRevokeCrossUserReturnsNotFound(t *testing.T) {
	db, mock, cleanup := newMCPTokenRepoMockDB(t)
	defer cleanup()

	r := NewMCPPersonalTokenRepository(db)
	now := time.Now().UTC()

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "mcp_personal_tokens" SET`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	_, err := r.Revoke(context.Background(), "user-b", "11111111-1111-4111-8111-111111111111", now)
	if !errors.Is(err, ErrMCPTokenNotFound) {
		t.Fatalf("Revoke() error = %v, want ErrMCPTokenNotFound", err)
	}
}

func TestMCPPersonalTokenRepoFindAuthByIDChecksActiveUser(t *testing.T) {
	db, mock, cleanup := newMCPTokenRepoMockDB(t)
	defer cleanup()

	r := NewMCPPersonalTokenRepository(db)
	now := time.Now().UTC()
	tokenID := "22222222-2222-4222-8222-222222222222"

	rows := sqlmock.NewRows([]string{
		"id", "user_id", "name", "token_hash", "token_prefix", "space_ids",
		"status", "rotated_from_id", "expires_at", "revoked_at", "last_used_at", "created_at", "updated_at",
		"user_status", "user_deleted_at",
	}).AddRow(tokenID, "user-1", "IDE", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "shmcp_22222222...", []byte(`["space-a"]`), mcptoken.StatusActive, sql.NullString{}, nil, nil, nil, now, now, "ACTIVE", nil)
	mock.ExpectQuery(`SELECT t\.id, t\.user_id.*FROM mcp_personal_tokens AS t JOIN users u ON u\.id = t\.user_id WHERE t\.id = \$1 LIMIT \$2`).
		WithArgs(tokenID, 1).
		WillReturnRows(rows)

	authRec, err := r.FindAuthByID(context.Background(), tokenID)
	if err != nil {
		t.Fatalf("FindAuthByID() error = %v", err)
	}
	if !authRec.UserActive || authRec.Token.UserID != "user-1" {
		t.Fatalf("unexpected authRec: %#v", authRec)
	}
}
