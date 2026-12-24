package repo

import (
	"context"
	"errors"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openUserIdentityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	stmts := []string{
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
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("create test table: %v", err)
		}
	}
	return db
}

func TestUserIdentityRepoFindOrCreateAndUpdate(t *testing.T) {
	db := openUserIdentityTestDB(t)
	r := NewUserIdentityRepository(db)
	ctx := context.Background()

	// First login creates both users row and user_identities row.
	first, err := r.FindOrCreateUserByIdentity(ctx, UpsertUserIdentityInput{
		Provider:       IdentityProviderGitHub,
		ProviderUserID: "424242",
		ProviderLogin:  "octocat",
		Email:          "octocat@example.com",
		AvatarURL:      "https://avatars.example.com/u/424242",
	})
	if err != nil {
		t.Fatalf("first FindOrCreateUserByIdentity: %v", err)
	}
	if !first.Created {
		t.Fatal("expected Created=true on first login")
	}
	if first.UserKey != "github:424242" {
		t.Fatalf("UserKey=%q want github:424242", first.UserKey)
	}
	if first.Username != "octocat" {
		t.Fatalf("Username=%q want octocat", first.Username)
	}
	if first.Identity.Provider != IdentityProviderGitHub || first.Identity.ProviderUserID != "424242" {
		t.Fatalf("unexpected identity: %+v", first.Identity)
	}

	// Second login reuses the exact same user and refreshes login/email/avatar.
	second, err := r.FindOrCreateUserByIdentity(ctx, UpsertUserIdentityInput{
		Provider:       IdentityProviderGitHub,
		ProviderUserID: "424242",
		ProviderLogin:  "octocat-renamed",
		Email:          "new@example.com",
		AvatarURL:      "https://avatars.example.com/u/424242?v=2",
	})
	if err != nil {
		t.Fatalf("second FindOrCreateUserByIdentity: %v", err)
	}
	if second.Created {
		t.Fatal("expected Created=false on repeat login")
	}
	if second.UserID != first.UserID || second.UserKey != first.UserKey {
		t.Fatalf("user mismatch: got (%s, %s) want (%s, %s)", second.UserID, second.UserKey, first.UserID, first.UserKey)
	}
	if second.Identity.ProviderLogin != "octocat-renamed" || second.Identity.Email != "new@example.com" {
		t.Fatalf("identity metadata not updated: %+v", second.Identity)
	}

	// Look up by provider + provider_user_id.
	found, err := r.FindByProviderUserID(ctx, IdentityProviderGitHub, "424242")
	if err != nil {
		t.Fatalf("FindByProviderUserID: %v", err)
	}
	if found.UserID != first.UserID {
		t.Fatalf("found.UserID=%q want %q", found.UserID, first.UserID)
	}
}

func TestUserIdentityRepoHandlesUsernameCollisionAndInactiveUsers(t *testing.T) {
	db := openUserIdentityTestDB(t)
	r := NewUserIdentityRepository(db)
	ctx := context.Background()

	// Seed an existing user holding username "alice".
	if err := db.Exec(`INSERT INTO users (id, user_key, username, status, extra) VALUES ('existing-u1', 'local:alice', 'alice', 'ACTIVE', '{}')`).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}

	// New GitHub user with login "alice" must fall back to unique user_key without failing unique index.
	bound, err := r.FindOrCreateUserByIdentity(ctx, UpsertUserIdentityInput{
		Provider:       IdentityProviderGitHub,
		ProviderUserID: "9001",
		ProviderLogin:  "alice",
	})
	if err != nil {
		t.Fatalf("FindOrCreateUserByIdentity with colliding login: %v", err)
	}
	if bound.Username != "github:9001" {
		t.Fatalf("Username=%q want fallback github:9001", bound.Username)
	}

	// Deactivate the user and confirm subsequent login is rejected.
	if err := db.Exec(`UPDATE users SET status = 'INACTIVE' WHERE id = ?`, bound.UserID).Error; err != nil {
		t.Fatalf("deactivate user: %v", err)
	}
	if _, err := r.FindOrCreateUserByIdentity(ctx, UpsertUserIdentityInput{
		Provider:       IdentityProviderGitHub,
		ProviderUserID: "9001",
		ProviderLogin:  "alice",
	}); !errors.Is(err, ErrUserAccountInactive) {
		t.Fatalf("expected ErrUserAccountInactive for inactive user, got %v", err)
	}
}
