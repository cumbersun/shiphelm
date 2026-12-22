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

func TestAbeeTodoStatusCandidatesRejectInvalidScopeBeforeDatabase(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeTodoRepository(db)
	end := time.Date(2026, 10, 20, 8, 30, 0, 0, time.UTC)
	for _, input := range []struct {
		env, app, chat, kind, debug string
		end                         time.Time
		cursor                      AbeeTodoStatusCursor
		limit                       int
	}{
		{"", "app", "chat", "daily", "", end, AbeeTodoStatusCursor{}, 2},
		{"test", "app", "chat", "daily", "reused", end, AbeeTodoStatusCursor{}, 2},
		{"prod", "app", "chat", "debug", "run", end, AbeeTodoStatusCursor{}, 2},
		{"test", "app", "chat", "daily", "", time.Time{}, AbeeTodoStatusCursor{}, 2},
		{"test", "app", "chat", "daily", "", end, AbeeTodoStatusCursor{ID: "bad"}, 2},
		{"test", "app", "chat", "daily", "", end, AbeeTodoStatusCursor{}, 101},
	} {
		if _, _, _, err := store.ListStatusCandidates(context.Background(), input.env, input.app, input.chat,
			input.kind, input.debug, input.end, input.cursor, input.limit); err == nil {
			t.Fatalf("accepted invalid scope: %+v", input)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeTodoStatusCandidatesPostgresIsolationAndPages(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	appID := "req6493-" + uuid.NewString()
	otherApp := "req6493-" + uuid.NewString()
	t.Cleanup(func() {
		for _, id := range []string{appID, otherApp} {
			if err := db.Exec("DELETE FROM lark_abee_group_todos WHERE app_id = ?", id).Error; err != nil {
				t.Error(err)
			}
			if err := db.Exec("DELETE FROM lark_abee_group_todo_sources WHERE app_id = ?", id).Error; err != nil {
				t.Error(err)
			}
		}
	})
	store := NewAbeeTodoRepository(db)
	end := time.Date(2026, 10, 20, 8, 30, 0, 0, time.UTC)
	seed := func(app, chat, kind, debug, message string, recognized time.Time) {
		t.Helper()
		item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat,
			SourceMessageID: message, SourceItemKey: "item", SourceVersion: "v1",
			MembershipGeneration: 1, RunKind: kind, DebugRunID: debug,
			Summary: "核对状态", AssigneeOpenID: "ou_test", DueDate: "2026-10-21",
			RecognizedAt: recognized, CreateAfter: recognized.Add(time.Minute)}
		if ok, err := store.Enqueue(ctx, item); err != nil || !ok {
			t.Fatalf("seed %s: ok=%v err=%v", message, ok, err)
		}
	}
	seed(appID, "oc_group", "daily", "", "om_1", end.Add(-3*time.Hour))
	seed(appID, "oc_group", "daily", "", "om_2", end.Add(-2*time.Hour))
	seed(appID, "oc_group", "daily", "", "om_3", end.Add(-time.Hour))
	seed(appID, "oc_group", "daily", "", "om_future", end)
	seed(appID, "oc_group", "debug", "smoke", "om_debug", end.Add(-time.Hour))
	seed(appID, "oc_other", "daily", "", "om_other_chat", end.Add(-time.Hour))
	seed(otherApp, "oc_group", "daily", "", "om_other_app", end.Add(-time.Hour))
	if _, err := store.CancelSource(ctx, "test", appID, "oc_group", "om_2"); err != nil {
		t.Fatal(err)
	}
	var got []AbeeTodoItem
	var cursor AbeeTodoStatusCursor
	for page := 0; page < 3; page++ {
		items, next, complete, err := store.ListStatusCandidates(ctx, "test", appID, "oc_group", "daily", "", end, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, items...)
		cursor = next
		if complete {
			break
		}
	}
	if len(got) != 3 || got[0].SourceMessageID != "om_1" || got[1].SourceMessageID != "om_2" ||
		got[1].Status != "CANCELLED" || got[2].SourceMessageID != "om_3" {
		t.Fatalf("daily scoped candidates: %+v", got)
	}
	debug, _, complete, err := store.ListStatusCandidates(ctx, "test", appID, "oc_group", "debug", "smoke", end, AbeeTodoStatusCursor{}, 2)
	if err != nil || !complete || len(debug) != 1 || debug[0].SourceMessageID != "om_debug" {
		t.Fatalf("debug scoped candidates: %+v complete=%v err=%v", debug, complete, err)
	}
}
