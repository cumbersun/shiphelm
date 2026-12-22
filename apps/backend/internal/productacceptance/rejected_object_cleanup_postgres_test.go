package productacceptance

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestUnpublishedObjectCleanupPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_CLEANUP_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated acceptance cleanup database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_cleanup_") {
		t.Fatal("dedicated disposable database required", name, err)
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS storage_objects(id uuid PRIMARY KEY,bucket text,object_key text,status text)`).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := NewStore(db)
	key := func() string {
		return "artifacts/unknown/missions/" + uuid.NewString() + "/" + uuid.NewString() + "/review.md"
	}
	t.Run("no queue and correct physical key", func(t *testing.T) {
		var absent bool
		if err := db.Raw(`SELECT to_regclass('public.product_acceptance_rejected_objects') IS NULL`).Scan(&absent).Error; err != nil || !absent {
			t.Fatal("cleanup table remains", err)
		}
		for _, base := range []string{"", "uploads/test", "artifacts", "artifacts/unknown", "uploads/artifacts"} {
			physical := key()
			if base != "" && !strings.HasPrefix(physical, base+"/") {
				physical = base + "/" + physical
			}
			calls := 0
			err := store.CleanupUnpublishedObject(ctx, "bucket-1", physical, base, func(_ context.Context, got string) error {
				calls++
				if got != physical {
					t.Error("physical key rewritten")
				}
				return nil
			})
			if err != nil || calls != 1 {
				t.Fatal(base, calls, err)
			}
		}
	})
	t.Run("all metadata states retain bytes", func(t *testing.T) {
		for _, status := range []string{"active", "deleted", "pending"} {
			object := key()
			if err := db.Exec(`INSERT INTO storage_objects(id,bucket,object_key,status) VALUES (?,'bucket-1',?,?)`, uuid.NewString(), object, status).Error; err != nil {
				t.Fatal(err)
			}
			if err := store.CleanupUnpublishedObject(ctx, "bucket-1", object, "", func(context.Context, string) error { t.Error("referenced file deleted"); return nil }); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("delete failure is returned without queue", func(t *testing.T) {
		failure := errors.New("provider unavailable")
		calls := 0
		err := store.CleanupUnpublishedObject(ctx, "bucket-1", key(), "", func(context.Context, string) error { calls++; return failure })
		if !errors.Is(err, failure) || calls != 1 {
			t.Fatal(calls, err)
		}
	})
	t.Run("unsafe keys rejected", func(t *testing.T) {
		for _, object := range []string{"", "artifacts/test/review.md", "artifacts/../" + uuid.NewString() + "/review.md", "foreign/" + uuid.NewString() + "/review.md"} {
			if err := store.CleanupUnpublishedObject(ctx, "bucket-1", object, "", func(context.Context, string) error { t.Error("unsafe delete"); return nil }); !errors.Is(err, ErrInvalidInput) {
				t.Fatal(object, err)
			}
		}
		if err := store.CleanupUnpublishedObject(ctx, "bucket-1", key(), "different-root", func(context.Context, string) error { t.Error("wrong prefix delete"); return nil }); !errors.Is(err, ErrInvalidInput) {
			t.Fatal(err)
		}
	})
	t.Run("no storage call inside transaction", func(t *testing.T) {
		err := store.Transaction(ctx, func(tx *Store) error {
			return tx.CleanupUnpublishedObject(ctx, "bucket-1", key(), "", func(context.Context, string) error { t.Error("transaction called storage"); return nil })
		})
		if !errors.Is(err, ErrInvalidState) {
			t.Fatal(err)
		}
	})
	t.Run("reference lookup failure retains bytes", func(t *testing.T) {
		if err := db.Exec(`ALTER TABLE storage_objects RENAME TO cleanup_reference_backup`).Error; err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`ALTER TABLE cleanup_reference_backup RENAME TO storage_objects`)
		if err := store.CleanupUnpublishedObject(ctx, "bucket-1", key(), "", func(context.Context, string) error { t.Error("failed reference lookup deleted bytes"); return nil }); err == nil {
			t.Fatal("reference failure hidden")
		}
	})
}
