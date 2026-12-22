package repo

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBusinessModuleDeleteAllowsBusinessOnlyAssociationPostgres(t *testing.T) {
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

	schema := "resource_pool_module_delete_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := db.Exec(fmt.Sprintf(`CREATE SCHEMA "%s"`, schema)).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() { _ = db.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schema)).Error })
	if err := db.Exec(fmt.Sprintf(`SET search_path TO "%s", public`, schema)).Error; err != nil {
		t.Fatalf("set search path: %v", err)
	}
	if err := db.Exec(`CREATE TABLE business_modules (
		id UUID PRIMARY KEY,
		space_id UUID NOT NULL,
		business_id UUID NOT NULL,
		name TEXT NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		version BIGINT NOT NULL DEFAULT 1,
		deleted_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL,
		updated_at TIMESTAMPTZ NOT NULL,
		updated_by UUID
	)`).Error; err != nil {
		t.Fatalf("create business_modules table: %v", err)
	}
	if err := db.Exec(`CREATE TABLE resource_pool_businesses (business_id UUID NOT NULL, user_id UUID NOT NULL)`).Error; err != nil {
		t.Fatalf("create resource_pool_businesses table: %v", err)
	}
	if err := db.Exec(`CREATE TABLE resource_pool_profile_modules (module_id UUID NOT NULL, user_id UUID NOT NULL)`).Error; err != nil {
		t.Fatalf("create resource_pool_profile_modules table: %v", err)
	}

	moduleID, spaceID, businessID, userID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	if err := db.Exec(`INSERT INTO business_modules (id, space_id, business_id, name, status, version, created_at, updated_at)
		VALUES (?, ?, ?, 'Module', 'ACTIVE', 1, ?, ?)`, moduleID, spaceID, businessID, now, now).Error; err != nil {
		t.Fatalf("insert business module: %v", err)
	}
	if err := db.Exec(`INSERT INTO resource_pool_businesses (business_id, user_id) VALUES (?, ?)`, businessID, userID).Error; err != nil {
		t.Fatalf("insert business-only resource pool association: %v", err)
	}

	repository := NewBusinessModuleRepository(db)
	counts, err := repository.CheckDelete(t.Context(), businessID.String(), moduleID.String())
	if err != nil {
		t.Fatalf("CheckDelete(): %v", err)
	}
	if counts.ChildrenCount != 0 || counts.BusinessReferencesCount != 0 || counts.PersonnelModuleReferencesCount != 0 {
		t.Fatalf("CheckDelete() = %#v, want zero module references despite business-only association", counts)
	}
	if _, err := repository.Delete(t.Context(), moduleID.String(), ""); err != nil {
		t.Fatalf("Delete() error = %v, want business-only association not to block module deletion", err)
	}

	var deletedAt *time.Time
	if err := db.Raw(`SELECT deleted_at FROM business_modules WHERE id = ?`, moduleID).Scan(&deletedAt).Error; err != nil {
		t.Fatalf("read module deletion state: %v", err)
	}
	if deletedAt == nil {
		t.Fatal("module was not soft-deleted")
	}
	var businessReferences int64
	if err := db.Raw(`SELECT count(*) FROM resource_pool_businesses WHERE business_id = ?`, businessID).Scan(&businessReferences).Error; err != nil {
		t.Fatalf("count business associations: %v", err)
	}
	if businessReferences != 1 {
		t.Fatalf("business association count = %d, want 1", businessReferences)
	}
}
