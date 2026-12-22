package repo

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeTodoTaskStatusEventsPostgresRoundTrip(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_task_status_events.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range strings.Split(string(migration), ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("apply task status event migration statement: %v", err)
		}
	}
	ctx := context.Background()
	app, guid := "task-status-"+uuid.NewString(), "guid-"+uuid.NewString()
	store := NewAbeeTodoRepository(db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM lark_abee_group_todo_task_status_events WHERE app_id=?", app)
		db.Exec("DELETE FROM lark_abee_group_todos WHERE app_id=?", app)
		db.Exec("DELETE FROM lark_abee_group_todo_sources WHERE app_id=?", app)
	})
	now := time.Now().UTC()
	item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_fixture", SourceMessageID: "om_" + uuid.NewString(), SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "daily", Summary: "status sync", AssigneeOpenID: "ou_fixture", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-time.Minute), CreateAfter: now.Add(time.Minute)}
	if ok, err := store.Enqueue(ctx, item); err != nil || !ok {
		t.Fatalf("seed TODO: ok=%v err=%v", ok, err)
	}
	if err := db.Raw("SELECT id FROM lark_abee_group_todos WHERE app_id=? AND source_message_id=?", app, item.SourceMessageID).Scan(&item).Error; err != nil {
		t.Fatal(err)
	}
	sourceURL := "https://lark.example/source/" + item.SourceMessageID
	if err := db.Exec("UPDATE lark_abee_group_todos SET status='CREATED',task_guid=?,source_url=? WHERE id=?::uuid", guid, sourceURL, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.EnqueueTaskStatusEvent(ctx, "test", app, "evt-1", guid, 5); err != nil {
		t.Fatal(err)
	}
	if err := store.EnqueueTaskStatusEvent(ctx, "test", app, "evt-1", guid, 5); err != nil {
		t.Fatal(err)
	}
	events, err := store.ClaimTaskStatusEvents(ctx, "test", app, 10, time.Minute)
	if err != nil || len(events) != 1 {
		t.Fatalf("duplicate event was not idempotent: count=%d err=%v", len(events), err)
	}
	oldClaim := events[0]
	if another, err := store.ClaimTaskStatusEvents(ctx, "test", app, 10, time.Minute); err != nil || len(another) != 0 {
		t.Fatalf("event was claimed twice while locked: count=%d err=%v", len(another), err)
	}
	if err := db.Exec("UPDATE lark_abee_group_todo_task_status_events SET locked_until=now()-interval '1 second' WHERE id=?::uuid", oldClaim.ID).Error; err != nil {
		t.Fatal(err)
	}
	events, err = store.ClaimTaskStatusEvents(ctx, "test", app, 10, time.Minute)
	if err != nil || len(events) != 1 || events[0].ClaimToken == oldClaim.ClaimToken {
		t.Fatalf("expired claim was not fenced/reclaimed: %+v err=%v", events, err)
	}
	doneAt, checkedAt, updatedAt := now.Add(-time.Second), now, now.Add(-500*time.Millisecond)
	if ok, err := store.FinishTaskStatusEvent(ctx, oldClaim, "done", updatedAt, &doneAt, checkedAt, ""); err != nil || ok {
		t.Fatalf("stale claim committed: ok=%v err=%v", ok, err)
	}
	ok, err := store.FinishTaskStatusEvent(ctx, events[0], "done", updatedAt, &doneAt, checkedAt, "")
	if err != nil || !ok {
		t.Fatalf("complete transition: ok=%v err=%v", ok, err)
	}
	saved, found, err := store.Load(ctx, item.ID, "test", app)
	if err != nil || !found || saved.Status != "COMPLETED" || saved.CompletedAt == nil || !saved.CompletedAt.Equal(doneAt) {
		t.Fatalf("completed TODO=%+v found=%v err=%v", saved, found, err)
	}
	if err := store.EnqueueTaskStatusEvent(ctx, "test", app, "evt-2", guid, 6); err != nil {
		t.Fatal(err)
	}
	events, err = store.ClaimTaskStatusEvents(ctx, "test", app, 10, time.Minute)
	if err != nil || len(events) != 1 {
		t.Fatalf("claim reopen event: count=%d err=%v", len(events), err)
	}
	ok, err = store.FinishTaskStatusEvent(ctx, events[0], "todo", updatedAt.Add(time.Second), nil, checkedAt.Add(time.Second), "")
	if err != nil || !ok {
		t.Fatalf("reopen transition: ok=%v err=%v", ok, err)
	}
	saved, found, err = store.Load(ctx, item.ID, "test", app)
	if err != nil || !found || saved.Status != "CREATED" || saved.CompletedAt != nil {
		t.Fatalf("reopened TODO=%+v found=%v err=%v", saved, found, err)
	}
	if err := db.Exec("UPDATE lark_abee_group_todo_task_status_events SET checked_at=now()-interval '2 minutes' WHERE app_id=?", app).Error; err != nil {
		t.Fatal(err)
	}
	queued, err := store.EnqueueTaskStatusReconciliations(ctx, "test", app, 25, time.Minute)
	if err != nil || queued != 1 {
		t.Fatalf("periodic reconciliation enqueue: count=%d err=%v", queued, err)
	}
	reconciles, err := store.ClaimTaskStatusEvents(ctx, "test", app, 10, time.Minute)
	if err != nil || len(reconciles) != 1 || reconciles[0].TriggerType != "RECONCILE" || reconciles[0].ObjectType != 0 {
		t.Fatalf("periodic reconciliation claim: events=%+v err=%v", reconciles, err)
	}
	if err := db.Exec("UPDATE lark_abee_group_todos SET status='CANCELLED',cancelled_at=now() WHERE id=?::uuid", item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.EnqueueTaskStatusEvent(ctx, "test", app, "evt-3", guid, 5); err != nil {
		t.Fatal(err)
	}
	events, err = store.ClaimTaskStatusEvents(ctx, "test", app, 10, time.Minute)
	if err != nil || len(events) != 0 {
		t.Fatalf("cancelled task enqueued status event: count=%d err=%v", len(events), err)
	}
}
