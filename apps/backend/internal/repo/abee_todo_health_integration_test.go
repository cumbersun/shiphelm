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

func TestAbeeTodoQueueHealthIsScoped(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	appID := "req6493-health-" + uuid.NewString()
	otherAppID := "req6493-health-" + uuid.NewString()
	t.Cleanup(func() {
		if err := db.Exec(`DELETE FROM lark_abee_group_todos WHERE environment = 'test' AND app_id IN (?, ?)`, appID, otherAppID).Error; err != nil {
			t.Error(err)
		}
		if err := db.Exec(`DELETE FROM lark_abee_group_todo_sources WHERE environment = 'test' AND app_id IN (?, ?)`, appID, otherAppID).Error; err != nil {
			t.Error(err)
		}
	})
	now := time.Now().UTC()
	item := AbeeTodoItem{Environment: "test", AppID: appID, ChatID: "oc_health",
		SourceMessageID: "om_health", SourceItemKey: "item-one", SourceVersion: "v1",
		MembershipGeneration: 1, RunKind: "debug", DebugRunID: "health-run",
		Summary: "核对任务", AssigneeOpenID: "ou_health", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly),
		RecognizedAt: now, CreateAfter: now.Add(time.Hour)}
	store := NewAbeeTodoRepository(db)
	if created, err := store.Enqueue(ctx, item); err != nil || !created {
		t.Fatalf("enqueue own item: created=%v err=%v", created, err)
	}
	item.AppID = otherAppID
	if created, err := store.Enqueue(ctx, item); err != nil || !created {
		t.Fatalf("enqueue other item: created=%v err=%v", created, err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET status = 'PRECHECK_BLOCKED'
WHERE environment = 'test' AND app_id = ?`, appID).Error; err != nil {
		t.Fatal(err)
	}
	health, err := store.QueueHealth(ctx, "test", appID)
	if err != nil || health.PrecheckBlocked != 1 || health.CreateUnknown != 0 ||
		health.DeleteUnknown != 0 || health.CancelNoGUID != 0 || health.PendingDeletes != 0 {
		t.Fatalf("unexpected own health: %+v err=%v", health, err)
	}
	other, err := store.QueueHealth(ctx, "test", otherAppID)
	if err != nil || other.PrecheckBlocked != 0 {
		t.Fatalf("other app leaked own health: %+v err=%v", other, err)
	}
	if _, err := store.QueueHealth(ctx, "test", ""); err == nil {
		t.Fatal("empty app scope accepted")
	}
}
