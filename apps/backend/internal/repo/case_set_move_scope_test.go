package repo

import (
	"context"
	"errors"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestCaseSetMoveKeepsModuleInCurrentSpace(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"CREATE TABLE case_sets(id TEXT PRIMARY KEY, space_id TEXT, business_id TEXT, catalog_type TEXT, module_id TEXT, version INTEGER, updated_at DATETIME, updated_by TEXT, deleted_at DATETIME)",
		"CREATE TABLE case_modules(id TEXT PRIMARY KEY, space_id TEXT, business_id TEXT, catalog_type TEXT, deleted_at DATETIME)",
		"INSERT INTO case_sets(id,space_id,business_id,catalog_type,module_id,version) VALUES ('set','one','biz','REQUIREMENT','original',1)",
		"INSERT INTO case_modules(id,space_id,business_id,catalog_type) VALUES ('outside','two','biz','REQUIREMENT'), ('inside','one','biz','REQUIREMENT')",
	} {
		if err = db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	sets := NewCaseSetRepository(db)
	if err := sets.Move(context.Background(), "set", "outside", "actor", 1); !errors.Is(err, ErrCaseSetModuleMismatch) {
		t.Fatalf("out-of-space move: %v", err)
	}
	if err := sets.Move(context.Background(), "set", "inside", "actor", 1); err != nil {
		t.Fatal(err)
	}
	got, err := sets.Get(context.Background(), "set")
	if err != nil || got.ModuleID != "inside" || got.Version != 2 {
		t.Fatalf("in-space move: %+v, %v", got, err)
	}
}
