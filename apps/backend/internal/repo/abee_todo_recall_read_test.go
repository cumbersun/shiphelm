package repo

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestAbeeTodoRecalledSourceReadPostgresRequiresExactScope(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	app := "recall-read-" + uuid.NewString()
	store := NewAbeeTodoRepository(db)
	ctx := context.Background()
	now := time.Now().UTC()
	t.Cleanup(func() {
		db.Exec("DELETE FROM lark_abee_group_todos WHERE app_id=?", app)
		db.Exec("DELETE FROM lark_abee_group_todo_sources WHERE app_id=?", app)
	})
	item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_here", SourceMessageID: "om_source", SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "daily", Summary: "核对记录", AssigneeOpenID: "ou_me", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now, CreateAfter: now.Add(time.Hour)}
	if ok, err := store.Enqueue(ctx, item); err != nil || !ok {
		t.Fatal("seed", err)
	}
	if recalled, err := store.IsSourceRecalled(ctx, "test", app, "oc_here", "om_source"); err != nil || recalled {
		t.Fatal("live source treated as recalled", err)
	}
	if _, err := store.CancelSource(ctx, "test", app, "oc_here", "om_source"); err != nil {
		t.Fatal(err)
	}
	for _, scope := range [][4]string{{"test", app, "oc_here", "om_source"}, {"prod", app, "oc_here", "om_source"}, {"test", app + "-other", "oc_here", "om_source"}, {"test", app, "oc_other", "om_source"}, {"test", app, "oc_here", "om_other"}} {
		got, err := store.IsSourceRecalled(ctx, scope[0], scope[1], scope[2], scope[3])
		want := scope == [4]string{"test", app, "oc_here", "om_source"}
		if err != nil || got != want {
			t.Fatalf("scope=%+v recalled=%v err=%v", scope, got, err)
		}
	}
}
