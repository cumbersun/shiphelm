package workbenchonboarding

import (
	"context"
	"errors"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
)

func TestCompletionPersistenceAndIsolation(t *testing.T) {
	dialect := gorm.Dialector(sqlite.Open(":memory:"))
	pg := os.Getenv("ONBOARDING_TEST_DSN")
	if pg != "" {
		dialect = postgres.Open(pg)
	}
	db, err := gorm.Open(dialect, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("../../sql/migrations/add_workbench_onboarding.sql")
	if err != nil {
		t.Fatal(err)
	}
	if pg != "" {
		name := "onboarding_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		sqlDB, _ := db.DB()
		sqlDB.SetMaxOpenConns(1)
		if err = db.Exec("CREATE SCHEMA " + name).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DROP SCHEMA " + name + " CASCADE"); sqlDB.Close() })
		if err = db.Exec("SET search_path TO " + name).Error; err != nil {
			t.Fatal(err)
		}
	} else {
		schema = []byte(strings.ReplaceAll(string(schema), "TIMESTAMP WITH TIME ZONE", "DATETIME"))
	}
	if err = db.Exec(string(schema)).Error; err != nil {
		t.Fatal(err)
	}
	store := Store{DB: db}
	ctx := context.Background()
	a := uuid.NewString()
	b := uuid.NewString()
	state, err := store.Get(ctx, a)
	if err != nil || state.Completed {
		t.Fatalf("initial %+v %v", state, err)
	}
	for i := 0; i < 2; i++ {
		if err = store.Complete(ctx, a); err != nil {
			t.Fatal("idempotent completion", err)
		}
	}
	state, err = (Store{DB: db}).Get(ctx, a)
	if err != nil || !state.Completed {
		t.Fatal("completion not persisted", err)
	}
	state, err = store.Get(ctx, b)
	if err != nil || state.Completed {
		t.Fatal("user isolation", err)
	}
	if err = store.Complete(ctx, ""); !errors.Is(err, ErrUserRequired) {
		t.Fatal("anonymous completion", err)
	}
	if _, err = store.Get(ctx, ""); !errors.Is(err, ErrUserRequired) {
		t.Fatal("anonymous query", err)
	}
	if err = db.Exec("DROP TABLE user_workbench_onboarding").Error; err != nil {
		t.Fatal(err)
	}
	if err = store.Complete(ctx, b); err == nil {
		t.Fatal("save failure swallowed")
	}
}
