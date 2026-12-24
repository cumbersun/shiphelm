package repo

import (
	"context"
	"errors"
	"strings"
	"testing"

	aicpauth "gateai_aicp/apps/backend/internal/pkg/auth"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openLocalAuthTestDB(t *testing.T) *gorm.DB {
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
			status TEXT NOT NULL DEFAULT 'ACTIVE',
			deleted_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			extra TEXT NOT NULL DEFAULT '{}'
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
	}
	for _, ddl := range ddls {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("exec ddl: %v", err)
		}
	}
	return db
}

func TestUserLocalCredentialRepoUpsertLookupAndIdempotency(t *testing.T) {
	db := openLocalAuthTestDB(t)
	credRepo := NewUserLocalCredentialRepository(db)
	ctx := context.Background()

	const (
		initialPassword = "ShipHelm-Init-Pass-2026!"
		rotatedPassword = "ShipHelm-Next-Pass-2026!"
	)

	first, err := credRepo.UpsertLocalCredential(ctx, UpsertLocalCredentialInput{
		Username:                "Admin",
		Password:                initialPassword,
		UpdatePasswordIfChanged: true,
	})
	if err != nil {
		t.Fatalf("first UpsertLocalCredential: %v", err)
	}
	if !first.Created || first.UserKey != "local:admin" || first.CredentialUsername != "admin" {
		t.Fatalf("unexpected first result: %+v", first)
	}

	found, err := credRepo.FindByUsername(ctx, "  ADMIN ")
	if err != nil {
		t.Fatalf("FindByUsername: %v", err)
	}
	if found.UserID != first.UserID || !found.Active {
		t.Fatalf("unexpected found user: %+v", found)
	}
	if found.PasswordHash == initialPassword || !strings.HasPrefix(found.PasswordHash, "$2") {
		t.Fatalf("expected salted bcrypt hash, got %q", found.PasswordHash)
	}
	if !aicpauth.VerifyPassword(found.PasswordHash, initialPassword) {
		t.Fatal("stored hash failed verification against initial password")
	}

	// Repeated upsert with same password is idempotent and does not recreate user or rotate hash.
	second, err := credRepo.UpsertLocalCredential(ctx, UpsertLocalCredentialInput{
		Username:                "admin",
		Password:                initialPassword,
		UpdatePasswordIfChanged: true,
	})
	if err != nil {
		t.Fatalf("second UpsertLocalCredential: %v", err)
	}
	if second.Created || second.UserID != first.UserID {
		t.Fatalf("expected idempotent reuse of user %s, got %+v", first.UserID, second)
	}
	foundAfterSecond, err := credRepo.FindByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("FindByUsername after second: %v", err)
	}
	if foundAfterSecond.PasswordHash != found.PasswordHash {
		t.Fatal("expected identical password hash when password did not change")
	}

	// Upsert with rotated password updates the stored hash while preserving the user ID.
	third, err := credRepo.UpsertLocalCredential(ctx, UpsertLocalCredentialInput{
		Username:                "admin",
		Password:                rotatedPassword,
		UpdatePasswordIfChanged: true,
	})
	if err != nil {
		t.Fatalf("third UpsertLocalCredential: %v", err)
	}
	if third.Created || third.UserID != first.UserID {
		t.Fatalf("expected same user on password rotation: %+v", third)
	}
	foundRotated, err := credRepo.FindByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("FindByUsername after rotation: %v", err)
	}
	if !aicpauth.VerifyPassword(foundRotated.PasswordHash, rotatedPassword) || aicpauth.VerifyPassword(foundRotated.PasswordHash, initialPassword) {
		t.Fatal("rotated password hash did not take effect")
	}

	// Disabled user must be rejected on upsert.
	if err := db.Exec(`UPDATE users SET status = 'INACTIVE' WHERE id = ?`, first.UserID).Error; err != nil {
		t.Fatalf("deactivate user: %v", err)
	}
	if _, err := credRepo.UpsertLocalCredential(ctx, UpsertLocalCredentialInput{
		Username: "admin",
		Password: rotatedPassword,
	}); !errors.Is(err, ErrUserAccountInactive) {
		t.Fatalf("expected ErrUserAccountInactive, got %v", err)
	}

	// Unknown username returns ErrLocalCredentialNotFound.
	if _, err := credRepo.FindByUsername(ctx, "nonexistent"); !errors.Is(err, ErrLocalCredentialNotFound) {
		t.Fatalf("expected ErrLocalCredentialNotFound, got %v", err)
	}
}
