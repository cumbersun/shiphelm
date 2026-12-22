package taskengine

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"
)

func TestManualDailyScanPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("TASK_PROGRESS_POSTGRES_TEST_DSN is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, "SET search_path TO pg_temp"); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../../../../sql/migrations/add_task_progress_jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, strings.ReplaceAll(string(migration), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE IF NOT EXISTS")); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(db, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	date := "2026-09-11"
	assertRun := func(manual, want bool, wantCursor string) {
		t.Helper()
		var acquired bool
		var cursor string
		var err error
		if manual {
			acquired, cursor, err = store.BeginManualDailyRun(ctx, date)
		} else {
			acquired, cursor, err = store.BeginDailyRun(ctx, date)
		}
		if err != nil || acquired != want || cursor != wantCursor {
			t.Fatalf("manual=%t acquired=%t cursor=%q error=%v", manual, acquired, cursor, err)
		}
	}
	assertRun(true, true, "")
	assertRun(true, false, "")
	assertRun(false, false, "")
	workspaceID, workItemID := NewID(), NewID()
	job, err := store.CreateDailyJob(ctx, workspaceID, workItemID, "", date)
	if err != nil || job.Duplicate {
		t.Fatalf("job=%+v error=%v", job, err)
	}
	if err := store.UpdateDailyRun(ctx, date, "last-item", true); err != nil {
		t.Fatal(err)
	}
	assertRun(false, false, "")
	assertRun(true, true, "") // completed scans restart at the first page immediately
	duplicate, err := store.CreateDailyJob(ctx, workspaceID, workItemID, "", date)
	if err != nil || !duplicate.Duplicate {
		t.Fatalf("duplicate=%+v error=%v", duplicate, err)
	}
	var count, generation int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM task_progress_jobs").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT latest_generation FROM task_progress_subjects").Scan(&generation); err != nil {
		t.Fatal(err)
	}
	if count != 1 || generation != 1 {
		t.Fatalf("count=%d generation=%d", count, generation)
	}
	if _, err := db.ExecContext(ctx, "UPDATE task_progress_daily_runs SET cursor='checkpoint', lease_until=NOW()-INTERVAL '1 second'"); err != nil {
		t.Fatal(err)
	}
	assertRun(true, true, "checkpoint") // interrupted scans resume their checkpoint
}
