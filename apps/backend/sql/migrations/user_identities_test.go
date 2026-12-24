package migrations

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// Mirrors scripts/sql/shiphelm/migrate.py single-transaction runner validation.
var migrateRunnerForbiddenPattern = regexp.MustCompile(
	`(?im)^[ \t]*(?:\\|(?:BEGIN|START\s+TRANSACTION|COMMIT|END|ROLLBACK|ABORT|PREPARE\s+TRANSACTION)(?:\s+(?:WORK|TRANSACTION|AND\s+(?:NO\s+)?CHAIN|ISOLATION|READ|DEFERRABLE|NOT\s+DEFERRABLE)\b|\s*;))`,
)

func TestUserIdentitiesMigrationComplianceAndIdempotency(t *testing.T) {
	raw, err := os.ReadFile("20261224_user_identities.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sqlText := string(raw)
	if strings.TrimSpace(sqlText) == "" {
		t.Fatal("migration SQL must not be empty")
	}
	if migrateRunnerForbiddenPattern.MatchString(sqlText) {
		t.Fatalf("migration violates scripts/sql/shiphelm/migrate.py single-transaction / psql-command rules")
	}
	if !strings.HasSuffix(strings.TrimSpace(sqlText), ";") {
		t.Fatal("migration must end with a terminated ';' statement")
	}

	db, err := gorm.Open(sqlite.Open("file:user-identities-migration?mode=memory&cache=shared&_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	for _, stmt := range []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY, user_key TEXT NOT NULL UNIQUE, username TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'ACTIVE')`,
		`INSERT INTO users (id, user_key, username, status) VALUES ('u-1', 'github:1001', 'octocat', 'ACTIVE')`,
		`INSERT INTO users (id, user_key, username, status) VALUES ('u-2', 'github:1002', 'hubot', 'ACTIVE')`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("setup statement failed (%s): %v", stmt, err)
		}
	}

	// Adapt PostgreSQL-only defaults/schema prefix for in-memory SQLite execution.
	sqliteSQL := strings.ReplaceAll(sqlText, "public.", "")
	sqliteSQL = strings.ReplaceAll(sqliteSQL, "DEFAULT gen_random_uuid()", "")
	sqliteSQL = strings.ReplaceAll(sqliteSQL, "DEFAULT now()", "DEFAULT CURRENT_TIMESTAMP")

	for run := 1; run <= 2; run++ {
		if err := db.Exec(sqliteSQL).Error; err != nil {
			t.Fatalf("migration run %d failed: %v", run, err)
		}
	}

	// Valid insert succeeds.
	if err := db.Exec(`INSERT INTO user_identities (id, user_id, provider, provider_user_id, provider_login, email, avatar_url)
		VALUES ('id-1', 'u-1', 'github', '1001', 'octocat', 'octo@example.com', 'https://avatars.example.com/1001')`).Error; err != nil {
		t.Fatalf("insert valid identity: %v", err)
	}

	// Duplicate (provider, provider_user_id) must be rejected by unique constraint.
	if err := db.Exec(`INSERT INTO user_identities (id, user_id, provider, provider_user_id, provider_login)
		VALUES ('id-dup', 'u-2', 'github', '1001', 'spoof')`).Error; err == nil {
		t.Fatal("expected unique constraint failure on duplicate (provider, provider_user_id)")
	}

	// Same provider_user_id under a different provider is allowed.
	if err := db.Exec(`INSERT INTO user_identities (id, user_id, provider, provider_user_id, provider_login)
		VALUES ('id-2', 'u-1', 'gitlab', '1001', 'octocat')`).Error; err != nil {
		t.Fatalf("insert same provider_user_id under different provider: %v", err)
	}

	// Foreign key to users(id) must reject non-existent user_id.
	if err := db.Exec(`INSERT INTO user_identities (id, user_id, provider, provider_user_id, provider_login)
		VALUES ('id-orphan', 'missing-user', 'github', '9999', 'ghost')`).Error; err == nil {
		t.Fatal("expected foreign key failure for missing user_id")
	}
}
