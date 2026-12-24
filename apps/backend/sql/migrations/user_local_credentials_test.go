package migrations

import (
	"os"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestUserLocalCredentialsMigrationComplianceAndIdempotency(t *testing.T) {
	raw, err := os.ReadFile("20261224_user_local_credentials.sql")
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

	db, err := gorm.Open(sqlite.Open("file:user-local-credentials-migration?mode=memory&cache=shared&_pragma=foreign_keys(1)"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	for _, stmt := range []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY, user_key TEXT NOT NULL UNIQUE, username TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'ACTIVE')`,
		`INSERT INTO users (id, user_key, username, status) VALUES ('u-1', 'local:admin', 'admin', 'ACTIVE')`,
		`INSERT INTO users (id, user_key, username, status) VALUES ('u-2', 'local:operator', 'operator', 'ACTIVE')`,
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
	if err := db.Exec(`INSERT INTO user_local_credentials (id, user_id, username, password_hash)
		VALUES ('cred-1', 'u-1', 'admin', '$2a$10$examplehashvalue123456789012345678901234567890123456789')`).Error; err != nil {
		t.Fatalf("insert valid credential: %v", err)
	}

	// Duplicate username must be rejected by unique constraint.
	if err := db.Exec(`INSERT INTO user_local_credentials (id, user_id, username, password_hash)
		VALUES ('cred-dup-user', 'u-2', 'admin', '$2a$10$anotherhashvalue12345678901234567890123456789012345678')`).Error; err == nil {
		t.Fatal("expected unique constraint failure on duplicate username")
	}

	// Duplicate user_id must be rejected by unique constraint.
	if err := db.Exec(`INSERT INTO user_local_credentials (id, user_id, username, password_hash)
		VALUES ('cred-dup-uid', 'u-1', 'admin2', '$2a$10$anotherhashvalue12345678901234567890123456789012345678')`).Error; err == nil {
		t.Fatal("expected unique constraint failure on duplicate user_id")
	}

	// Foreign key to users(id) must reject non-existent user_id.
	if err := db.Exec(`INSERT INTO user_local_credentials (id, user_id, username, password_hash)
		VALUES ('cred-orphan', 'missing-user', 'ghost', '$2a$10$anotherhashvalue12345678901234567890123456789012345678')`).Error; err == nil {
		t.Fatal("expected foreign key failure for missing user_id")
	}
}
