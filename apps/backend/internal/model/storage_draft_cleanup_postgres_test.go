package model

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestStorageDraftCleanupPostgresBindingRace(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatalf("non-test database: %q %v", database, err)
	}
	cleaner := NewStorageObjectsModel(sqlx.NewSqlConnFromDB(db)).(StorageDraftCleaner)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	seed := func() string {
		t.Helper()
		id := uuid.NewString()
		_, err := db.ExecContext(ctx, `INSERT INTO storage_objects (id,object_key,status,created_at) VALUES ($1,$2,'DRAFT',now()-interval '2 days')`, id, "test/"+id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Observe a real PostgreSQL lock wait, rather than assuming goroutine timing.
	waitForLock := func(fragment string) {
		t.Helper()
		deadline := time.NewTimer(3 * time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var waiting bool
			err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND position($1 in query)>0)`, fragment).Scan(&waiting)
			if err != nil {
				t.Fatal(err)
			}
			if waiting {
				return
			}
			select {
			case <-deadline.C:
				t.Fatal("expected competing operation to wait on row lock")
			case <-ticker.C:
			}
		}
	}
	t.Run("binding wins and cleanup rechecks ACTIVE", func(t *testing.T) {
		id := seed()
		binding, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer binding.Rollback()
		if _, err := binding.ExecContext(ctx, `UPDATE storage_objects SET status='ACTIVE' WHERE id=$1 AND deleted_at IS NULL`, id); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			removed, err := cleaner.CleanupDraft(ctx, id, time.Now(), func(context.Context, string) error {
				return errors.New("activated object must never be deleted")
			})
			if removed && err == nil {
				err = errors.New("activated object was deleted")
			}
			done <- err
		}()
		waitForLock(`"storage_objects" where id`)
		if err := binding.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		var status string
		var deleted sql.NullTime
		if err := db.QueryRowContext(ctx, `SELECT status,deleted_at FROM storage_objects WHERE id=$1`, id).Scan(&status, &deleted); err != nil || status != "ACTIVE" || deleted.Valid {
			t.Fatalf("status=%s deleted=%v err=%v", status, deleted, err)
		}
	})
	t.Run("cleanup wins and binding cannot revive deleted object", func(t *testing.T) {
		id := seed()
		deleting := make(chan struct{})
		release := make(chan struct{})
		defer func() {
			select {
			case <-release:
			default:
				close(release)
			}
		}()
		done := make(chan error, 1)
		go func() {
			removed, err := cleaner.CleanupDraft(ctx, id, time.Now(), func(_ context.Context, key string) error {
				if !strings.HasSuffix(key, id) {
					return errors.New("incorrect locked object key")
				}
				close(deleting)
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			if !removed && err == nil {
				err = errors.New("draft was not removed")
			}
			done <- err
		}()
		select {
		case <-deleting:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		bindingResult := make(chan error, 1)
		go func() {
			var found string
			bindingResult <- db.QueryRowContext(ctx, `SELECT id FROM storage_objects WHERE id=$1 AND deleted_at IS NULL FOR UPDATE /* feedback binding race */`, id).Scan(&found)
		}()
		waitForLock("feedback binding race")
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := <-bindingResult; !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("deleted object remained bindable: %v", err)
		}
	})
}
