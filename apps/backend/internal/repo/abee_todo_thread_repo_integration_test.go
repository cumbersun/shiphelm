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

func TestAbeeTodoThreadRepositoryPostgresCoverageAndGeneration(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_threads.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal("apply TODO thread migration:", err)
	}
	ctx := context.Background()
	app := "req6493-" + uuid.NewString()
	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM lark_abee_group_todo_threads WHERE environment = 'test' AND app_id = ?`, app).Error; err != nil {
			t.Error(err)
		}
		if err := db.Exec(`DELETE FROM lark_abee_group_todo_thread_coverage WHERE environment = 'test' AND app_id = ?`, app).Error; err != nil {
			t.Error(err)
		}
	})
	store := NewAbeeTodoThreadRepository(db)
	start := time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC)
	cursor, err := store.BackfillCursor(ctx, "test", app, "oc_group", 1, start)
	if err != nil || !cursor.Equal(start) {
		t.Fatalf("initial cursor=%s err=%v", cursor, err)
	}
	ready, err := store.CoverageReady(ctx, "test", app, "oc_group", 1, start, start.Add(time.Hour))
	if err != nil || ready {
		t.Fatalf("missing coverage ready=%v err=%v", ready, err)
	}
	if err := store.MarkCovered(ctx, "test", app, "oc_group", 1, start, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	ready, err = store.CoverageReady(ctx, "test", app, "oc_group", 1, start, start.Add(time.Hour))
	if err != nil || !ready {
		t.Fatalf("complete empty window ready=%v err=%v", ready, err)
	}
	if err := store.MarkCovered(ctx, "test", app, "oc_group", 1, start.Add(2*time.Hour), start.Add(3*time.Hour)); err == nil {
		t.Fatal("gap was marked as contiguous coverage")
	}
	for _, scope := range []struct {
		env, app, chat string
		gen            int
		want           time.Time
	}{
		{"test", app, "oc_group", 1, start},
		{"test", app, "oc_group", 2, start.Add(8 * time.Hour)},
		{"prod", app, "oc_group", 1, start.Add(8 * time.Hour)},
		{"test", app + "-other", "oc_group", 1, start.Add(8 * time.Hour)},
		{"test", app, "oc_other", 1, start.Add(8 * time.Hour)},
	} {
		got, err := store.CoverageBaseline(ctx, scope.env, scope.app, scope.chat, scope.gen, start.Add(8*time.Hour))
		if err != nil || !got.Equal(scope.want) {
			t.Fatalf("coverage baseline scope=%+v got=%s err=%v", scope, got, err)
		}
	}
	if err := store.Remember(ctx, "test", app, "oc_group", 1, []string{"omt_old", "omt_new", "omt_old"}); err != nil {
		t.Fatal(err)
	}
	ids, err := store.KnownThreadIDs(ctx, "test", app, "oc_group", 1)
	if err != nil || len(ids) != 2 || ids[0] != "omt_new" || ids[1] != "omt_old" {
		t.Fatalf("known threads=%v err=%v", ids, err)
	}
	other, err := store.KnownThreadIDs(ctx, "test", app, "oc_group", 2)
	if err != nil || len(other) != 0 {
		t.Fatalf("new membership inherited old threads=%v err=%v", other, err)
	}
	ready, err = store.CoverageReady(ctx, "test", app, "oc_group", 2, start, start.Add(time.Hour))
	if err != nil || ready {
		t.Fatalf("new membership inherited old coverage=%v err=%v", ready, err)
	}
}
