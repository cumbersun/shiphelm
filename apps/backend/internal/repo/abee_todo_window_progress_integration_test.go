package repo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeTodoWindowProgressPostgresCASAndGeneration(t *testing.T) {
	testAbeeTodoProgressDuration(t, 2*time.Minute)
}
func TestAbeeTodoHalfDayProgressPostgresCASAndGeneration(t *testing.T) {
	testAbeeTodoProgressDuration(t, 12*time.Hour)
}
func testAbeeTodoProgressDuration(t *testing.T, duration time.Duration) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_window_progress.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	runMigration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_runs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(runMigration)).Error; err != nil {
		t.Fatal(err)
	}
	app := "req6493-" + uuid.NewString()
	t.Cleanup(func() {
		db.Exec(`DELETE FROM lark_abee_group_todo_window_progress WHERE app_id = ?`, app)
		db.Exec(`DELETE FROM lark_abee_group_todo_runs WHERE app_id = ?`, app)
	})
	store := NewAbeeTodoWindowProgressRepository(db)
	ctx := context.Background()
	baseline := time.Date(2026, 10, 20, 1, 3, 0, 0, time.UTC)
	cursor, err := store.Cursor(ctx, "test", app, "oc_group", 1, baseline)
	if err != nil || !cursor.Equal(baseline) {
		t.Fatalf("initial cursor=%s err=%v", cursor, err)
	}
	end := baseline.Add(duration)
	runs := NewAbeeTodoRunRepository(db)
	runID, err := runs.Freeze(ctx, AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 1,
		RunKind: "daily", WindowStart: baseline, WindowEnd: end,
		EvidenceDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Advance(ctx, "test", app, "oc_group", 1, baseline, end, runID); err == nil {
		t.Fatal("unreviewed window advanced cursor")
	}
	if _, err := runs.RecordReview(ctx, runID, "test", app,
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", "no_todo"); err != nil {
		t.Fatal(err)
	}
	if err := store.Advance(ctx, "test", app, "oc_group", 1, baseline, end, runID); err != nil {
		t.Fatal(err)
	}
	if err := store.Advance(ctx, "test", app, "oc_group", 1, baseline, end, runID); err == nil {
		t.Fatal("stale replay advanced cursor")
	}
	cursor, err = store.Cursor(ctx, "test", app, "oc_group", 1, baseline.Add(time.Hour))
	if err != nil || !cursor.Equal(end) {
		t.Fatalf("later restart baseline skipped unprocessed history: cursor=%s err=%v", cursor, err)
	}
	other, err := store.Cursor(ctx, "test", app, "oc_group", 2, baseline.Add(time.Hour))
	if err != nil || !other.Equal(baseline.Add(time.Hour)) {
		t.Fatalf("rejoin cursor=%s err=%v", other, err)
	}
}
