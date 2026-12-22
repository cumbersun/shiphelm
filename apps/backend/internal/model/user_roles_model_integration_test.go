package model

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestReplaceActiveRoleByUserIDPostgres(t *testing.T) {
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
	t.Cleanup(func() { _ = sqlDB.Close() })

	schema := "resource_pool_roles_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := db.Exec(fmt.Sprintf(`CREATE SCHEMA "%s"`, schema)).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() { _ = db.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schema)).Error })
	quotedUsers := fmt.Sprintf(`"%s"."users"`, schema)
	quotedRoles := fmt.Sprintf(`"%s"."user_roles"`, schema)
	for _, statement := range []string{
		fmt.Sprintf(`CREATE TABLE %s (id UUID PRIMARY KEY)`, quotedUsers),
		fmt.Sprintf(`CREATE TABLE %s (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), user_id UUID NOT NULL, role_id UUID NOT NULL, deleted_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), UNIQUE (user_id, role_id))`, quotedRoles),
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("create test table: %v", err)
		}
	}

	userID, previousRoleID, selectedRoleID := uuid.New(), uuid.New(), uuid.New()
	if err := db.Exec(fmt.Sprintf(`INSERT INTO %s (id) VALUES (?)`, quotedUsers), userID).Error; err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if err := db.Exec(fmt.Sprintf(`INSERT INTO %s (user_id, role_id) VALUES (?, ?), (?, ?)`, quotedRoles), userID, previousRoleID, userID, uuid.New()).Error; err != nil {
		t.Fatalf("insert existing roles: %v", err)
	}

	conn := sqlx.NewSqlConn("postgres", dsn)
	if closer, ok := conn.(interface{ Close() error }); ok {
		t.Cleanup(func() { _ = closer.Close() })
	}
	model := newUserRolesModel(conn, quotedRoles, quotedUsers)
	ctx := context.Background()
	if err := model.ReplaceActiveRoleByUserID(ctx, userID.String(), selectedRoleID.String()); err != nil {
		t.Fatalf("replace active role: %v", err)
	}
	var activeRoleIDs []string
	if err := db.Raw(fmt.Sprintf(`SELECT role_id::text FROM %s WHERE user_id = ? AND deleted_at IS NULL`, quotedRoles), userID).Scan(&activeRoleIDs).Error; err != nil {
		t.Fatalf("read replaced roles: %v", err)
	}
	if len(activeRoleIDs) != 1 || activeRoleIDs[0] != selectedRoleID.String() {
		t.Fatalf("active role ids = %v, want only %s", activeRoleIDs, selectedRoleID)
	}

	if err := model.ReplaceActiveRoleByUserID(ctx, userID.String(), ""); err != nil {
		t.Fatalf("clear active roles: %v", err)
	}
	var activeCount int64
	if err := db.Raw(fmt.Sprintf(`SELECT count(*) FROM %s WHERE user_id = ? AND deleted_at IS NULL`, quotedRoles), userID).Scan(&activeCount).Error; err != nil {
		t.Fatalf("count active roles: %v", err)
	}
	if activeCount != 0 {
		t.Fatalf("active role count after clear = %d, want 0 (previous %s)", activeCount, previousRoleID)
	}
}
