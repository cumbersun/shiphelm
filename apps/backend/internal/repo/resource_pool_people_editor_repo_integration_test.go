package repo

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestReplaceResourcePoolRolePostgresWithLegacyUniqueConstraint(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("RESOURCE_POOL_POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("RESOURCE_POOL_POSTGRES_TEST_DSN is not set")
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get database connection: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	schema := "resource_pool_editor_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := db.Exec(fmt.Sprintf(`CREATE SCHEMA "%s"`, schema)).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() { _ = db.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schema)).Error })
	if err := db.Exec(fmt.Sprintf(`SET search_path TO "%s", public`, schema)).Error; err != nil {
		t.Fatalf("set search path: %v", err)
	}
	if err := db.Exec(`CREATE TABLE user_roles (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID NOT NULL,
		role_id UUID NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		deleted_at TIMESTAMPTZ,
		CONSTRAINT uk_user_roles_user_role UNIQUE (user_id, role_id)
	)`).Error; err != nil {
		t.Fatalf("create user_roles table: %v", err)
	}

	userID, previousRoleID, selectedRoleID := uuid.New(), uuid.New(), uuid.New()
	if err := db.Exec(`INSERT INTO user_roles (user_id, role_id, deleted_at) VALUES (?, ?, now()), (?, ?, NULL)`,
		userID, selectedRoleID, userID, previousRoleID).Error; err != nil {
		t.Fatalf("insert existing roles: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return replaceResourcePoolRole(tx, userID, &selectedRoleID)
	}); err != nil {
		t.Fatalf("replace role: %v", err)
	}

	var activeRoles []struct {
		RoleID uuid.UUID `gorm:"column:role_id"`
	}
	if err := db.Raw(`SELECT role_id FROM user_roles WHERE user_id = ? AND deleted_at IS NULL`, userID).Scan(&activeRoles).Error; err != nil {
		t.Fatalf("read active roles: %v", err)
	}
	if len(activeRoles) != 1 || activeRoles[0].RoleID != selectedRoleID {
		t.Fatalf("active roles = %v, want only %s", activeRoles, selectedRoleID)
	}
	var rowCount int64
	if err := db.Raw(`SELECT count(*) FROM user_roles WHERE user_id = ?`, userID).Scan(&rowCount).Error; err != nil {
		t.Fatalf("count role rows: %v", err)
	}
	if rowCount != 2 {
		t.Fatalf("role row count = %d, want 2 (reuse historical binding)", rowCount)
	}
}
