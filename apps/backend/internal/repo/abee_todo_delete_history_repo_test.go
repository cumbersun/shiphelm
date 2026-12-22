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

func TestAbeeTodoDeleteHistoryPostgresFencesAndFairRetries(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	app := "delete-history-" + uuid.NewString()
	ctx := context.Background()
	store := NewAbeeTodoRepository(db)
	now := time.Now().UTC()
	t.Cleanup(func() {
		db.Exec("DELETE FROM lark_abee_group_todos WHERE app_id=?", app)
		db.Exec("DELETE FROM lark_abee_group_todo_sources WHERE app_id=?", app)
	})
	for _, msg := range []string{"om_a", "om_b", "om_c"} {
		item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_here", SourceMessageID: msg, SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "daily", Summary: "核对记录", AssigneeOpenID: "ou_me", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now, CreateAfter: now.Add(time.Hour)}
		if ok, err := store.Enqueue(ctx, item); err != nil || !ok {
			t.Fatal("seed", err)
		}
		if err := db.Exec("UPDATE lark_abee_group_todos SET status='CREATED',task_guid=? WHERE app_id=? AND source_message_id=?", uuid.NewString(), app, msg).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := store.CancelSource(ctx, "test", app, "oc_here", msg); err != nil {
			t.Fatal(err)
		}
	}
	claim := func(want string) AbeeTodoItem {
		t.Helper()
		rows, err := store.ClaimPendingDeletes(ctx, "test", app, 1, 120)
		if err != nil || len(rows) != 1 || rows[0].SourceMessageID != want {
			t.Fatalf("claim want=%s rows=%+v err=%v", want, rows, err)
		}
		return rows[0]
	}
	completed := now.Add(-time.Minute).Truncate(time.Millisecond)
	first := claim("om_a")
	if ok, err := store.PrepareClaimedDelete(ctx, first, &completed); err != nil || !ok {
		t.Fatal("completion preparation", err)
	}
	if ok, err := store.FinishClaimedDelete(ctx, first, false); err != nil || !ok {
		t.Fatal("lost delete response", err)
	}
	var saved struct {
		Status      string
		CompletedAt *time.Time
	}
	if err := db.Raw("SELECT status,completed_at FROM lark_abee_group_todos WHERE id=?::uuid", first.ID).Scan(&saved).Error; err != nil || saved.Status != "DELETE_UNKNOWN" || saved.CompletedAt == nil || !saved.CompletedAt.Equal(completed) {
		t.Fatalf("history lost %+v %v", saved, err)
	}
	second := claim("om_b")
	forged := second
	forged.AppID = "other"
	if ok, err := store.PrepareClaimedDelete(ctx, forged, &completed); err != nil || ok {
		t.Fatal("wrong app prepared", err)
	}
	if ok, err := store.PrepareClaimedDelete(ctx, second, &completed); err != nil || !ok {
		t.Fatal(err)
	}
	if ok, err := store.PrepareClaimedDelete(ctx, second, nil); err != nil || !ok {
		t.Fatal("open status should retain previous completion", err)
	}
	if ok, err := store.DeferUnsentDelete(ctx, second); err != nil || !ok {
		t.Fatal("known unsent retry", err)
	}
	if ok, err := store.PrepareClaimedDelete(ctx, second, &completed); err != nil || ok {
		t.Fatal("stale preparation accepted", err)
	}
	if ok, err := store.FinishClaimedDelete(ctx, second, true); err != nil || ok {
		t.Fatal("old attempt overwrote retry", err)
	}
	third := claim("om_c") // failed oldest row must rotate behind an untouched row.
	if err := db.Exec("UPDATE lark_abee_group_todos SET locked_until=now()-interval '1 second' WHERE id=?::uuid", third.ID).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := store.PrepareClaimedDelete(ctx, third, &completed); err != nil || ok {
		t.Fatal("expired delete authorized", err)
	}
	if _, err := store.MarkExpiredDeletesUnknown(ctx, "test", app); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.DeferUnsentDelete(ctx, third); err != nil || ok {
		t.Fatal("older process overwrote recovered unknown", err)
	}
	retry := claim("om_b")
	if retry.CompletedAt == nil || !retry.CompletedAt.Equal(completed) {
		t.Fatal("previous history erased")
	}

	if ok, err := store.PrepareClaimedDelete(ctx, retry, nil); err != nil || !ok {
		t.Fatal(err)
	}
	if ok, err := store.FinishClaimedDelete(ctx, retry, true); err != nil || !ok {
		t.Fatal(err)
	}
	if err := db.Raw("SELECT status,completed_at FROM lark_abee_group_todos WHERE id=?::uuid", retry.ID).Scan(&saved).Error; err != nil || saved.Status != "CANCELLED" || saved.CompletedAt == nil || !saved.CompletedAt.Equal(completed) {
		t.Fatalf("cancelled history %+v %v", saved, err)
	}
}
