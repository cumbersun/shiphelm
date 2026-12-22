package repo

import (
	"context"
	"github.com/google/uuid"
	"os"
	"sync"
	"testing"
	"time"
)

// Use only a disposable DB with the TODO migrations including source_rechecks.
func TestAbeeTodoSourceRecheckPostgresFairRecovery(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	for _, name := range []string{"group_todo_runs", "group_todos", "group_todo_owners", "group_todo_run_links", "group_todo_precheck_block", "group_todo_prechecking", "group_todo_deleting", "group_todo_source_url", "group_todo_recovery_tasklist", "group_todo_due_at", "group_todo_object_reference", "group_todo_fulfilled", "group_todo_source_rechecks"} {
		b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + name + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(e)
		}
	}
	app := "source-check-" + uuid.NewString()
	ctx := context.Background()
	store := NewAbeeTodoRepository(db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM lark_abee_group_todos WHERE app_id IN (?,?)", app, app+"-other")
		db.Exec("DELETE FROM lark_abee_group_todo_sources WHERE app_id IN (?,?)", app, app+"-other")
	})
	membership := NewAbeeGroupMembershipRepository(db)
	for _, v := range []struct{ env, app string }{{"test", app}, {"prod", app}, {"test", app + "-other"}} {
		if _, err := membership.ApplyCompleteSnapshot(ctx, v.env, v.app, []string{"oc_a", "oc_b"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		db.Exec("DELETE FROM lark_abee_group_memberships WHERE app_id IN (?,?)", app, app+"-other")
		db.Exec("DELETE FROM lark_abee_group_membership_refreshes WHERE app_id IN (?,?)", app, app+"-other")
	})
	now := time.Now().UTC()
	for _, row := range []struct{ env, app, chat, msg string }{{"test", app, "oc_a", "om_pending"}, {"test", app, "oc_a", "om_created"}, {"test", app, "oc_b", "om_other_chat"}, {"test", app + "-other", "oc_a", "om_other_app"}, {"prod", app, "oc_a", "om_other_env"}} {
		item := AbeeTodoItem{Environment: row.env, AppID: row.app, ChatID: row.chat, SourceMessageID: row.msg, SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "daily", Summary: "整理验收", AssigneeOpenID: "ou_me", DueDate: "2026-10-21", RecognizedAt: now, CreateAfter: now.Add(time.Hour)}
		if ok, err := store.Enqueue(ctx, item); err != nil || !ok {
			t.Fatalf("seed %v", err)
		}
	}
	if err := db.Exec("UPDATE lark_abee_group_todos SET status='CREATED',task_guid=? WHERE app_id=? AND source_message_id='om_created'", uuid.NewString(), app).Error; err != nil {
		t.Fatal(err)
	}
	scope := AbeeTodoSourceRecheckScope{Environment: "test", AppID: app, ChatIDs: []string{"oc_a"}, MembershipMaxAge: 2 * time.Minute, Interval: time.Minute, Limit: 1}
	var wg sync.WaitGroup
	claims := make(chan []AbeeTodoSourceRecheck, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, err := store.ClaimSourceRechecks(ctx, scope)
			if err != nil {
				t.Error(err)
			}
			claims <- rows
		}()
	}
	wg.Wait()
	close(claims)
	byID := map[string]AbeeTodoSourceRecheck{}
	for rows := range claims {
		if len(rows) != 1 {
			t.Fatalf("claim length %d", len(rows))
		}
		r := rows[0]
		if r.Environment != "test" || r.AppID != app || r.ChatID != "oc_a" || r.Revision != 1 || byID[r.SourceMessageID].Revision != 0 {
			t.Fatalf("scope or duplicate %+v", r)
		}
		byID[r.SourceMessageID] = r
	}
	if len(byID) != 2 {
		t.Fatalf("claims %v", byID)
	}
	if rows, err := store.ClaimSourceRechecks(ctx, scope); err != nil || len(rows) != 0 {
		t.Fatalf("hot retry %v %v", rows, err)
	}
	pending := byID["om_pending"]
	if ok, err := store.FinishSourceRecheck(ctx, pending, "SOURCE_READ_FAILED"); err != nil || !ok {
		t.Fatal("finish", err)
	}
	if err := db.Exec("UPDATE lark_abee_group_todo_sources SET source_check_started_at=now()-interval '2 minutes' WHERE app_id=? AND source_message_id='om_pending'", app).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := store.ClaimSourceRechecks(ctx, scope)
	if err != nil || len(rows) != 1 || rows[0].SourceMessageID != "om_pending" || rows[0].Revision != 2 {
		t.Fatalf("crash recovery %v %v", rows, err)
	}
	if ok, err := store.FinishSourceRecheck(ctx, pending, ""); err != nil || ok {
		t.Fatal("stale attempt overwrote new claim", err)
	}
	for _, id := range []string{"om_pending", "om_created"} {
		if ok, err := store.CancelRecheckedSource(ctx, byID[id], scope.MembershipMaxAge); err != nil || !ok {
			t.Fatal("joined source cancellation", err)
		}
		cancelled := []AbeeTodoItem{}
		err := db.Raw("SELECT status,cancelled_at,completed_at FROM lark_abee_group_todos WHERE app_id=? AND source_message_id=?", app, id).Scan(&cancelled).Error
		want := "CANCELLED"
		if id == "om_created" {
			want = "CANCEL_PENDING"
		}
		if err != nil || len(cancelled) != 1 || cancelled[0].Status != want || cancelled[0].CancelledAt == nil || cancelled[0].CompletedAt != nil {
			t.Fatalf("cancel %s %+v %v", id, cancelled, err)
		}
	}
	if err := db.Exec("UPDATE lark_abee_group_todo_sources SET source_check_started_at=NULL WHERE app_id=?", app).Error; err != nil {
		t.Fatal(err)
	}
	if rows, err := store.ClaimSourceRechecks(ctx, scope); err != nil || len(rows) != 0 {
		t.Fatalf("recalled scanned again %v %v", rows, err)
	}
	if _, err := membership.ApplyCompleteSnapshot(ctx, "test", app, []string{"oc_a", "oc_b"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	scope.ChatIDs = []string{"oc_b"}
	scoped, err := store.ClaimSourceRechecks(ctx, scope)
	if err != nil || len(scoped) != 1 {
		t.Fatalf("joined source %+v %v", scoped, err)
	}
	if err := db.Exec("UPDATE lark_abee_group_membership_refreshes SET refreshed_at=now()-interval '1 hour' WHERE environment='test' AND app_id=?", app).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := store.CancelRecheckedSource(ctx, scoped[0], 2*time.Minute); err != nil || ok {
		t.Fatal("stale membership accepted cancellation", err)
	}
	if _, err := membership.ApplyCompleteSnapshot(ctx, "test", app, []string{"oc_a"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.CancelRecheckedSource(ctx, scoped[0], 2*time.Minute); err != nil || ok {
		t.Fatal("left chat accepted new cancellation", err)
	}
	if _, err := membership.ApplyCompleteSnapshot(ctx, "test", app, []string{"oc_a", "oc_b"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.CancelRecheckedSource(ctx, scoped[0], 2*time.Minute); err != nil || ok {
		t.Fatal("rejoined generation accepted old cancellation", err)
	}

	for _, bad := range []AbeeTodoSourceRecheckScope{{Environment: "test", AppID: app, MembershipMaxAge: 2 * time.Minute, Interval: time.Minute, Limit: 1}, {Environment: "test", AppID: app, ChatIDs: []string{"oc_a"}, Interval: time.Second, Limit: 1}} {
		if _, err := store.ClaimSourceRechecks(ctx, bad); err == nil {
			t.Fatal("unbounded scope accepted")
		}
	}
	if ok, err := store.FinishSourceRecheck(ctx, pending, "HTTP raw error with secret"); err == nil || ok {
		t.Fatal("raw error persisted")
	}
}
