package repo

import (
	"context"
	"github.com/google/uuid"
	"os"
	"sync"
	"testing"
	"time"
)

func TestAbeeTodoTasklistRecoveryPostgresFrozenClaimAndScope(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	for _, name := range []string{"group_todos", "group_todo_owners", "group_todo_runs", "group_todo_run_links", "group_todo_precheck_block", "group_todo_prechecking", "group_todo_deleting", "group_todo_source_url", "group_todo_due_at", "group_todo_object_reference", "group_todo_fulfilled", "group_todo_recovery_tasklist"} {
		raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_" + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Exec(string(raw)).Error; err != nil {
			t.Fatal(name, err)
		}
	}
	ctx := context.Background()
	r := NewAbeeTodoRepository(db)
	now := time.Now().UTC()
	app := "recovery-app"
	id := uuid.NewString()
	list := uuid.NewString()
	origin := "https://example.com/source"
	item := AbeeTodoItem{ID: id, Environment: "test", AppID: app, ChatID: "oc_test", SourceMessageID: "om_lost", SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "daily", Summary: "test", AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-time.Hour), CreateAfter: now.Add(-time.Minute)}
	if ok, err := r.Enqueue(ctx, item); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var ids []string
	if err := db.Raw(`SELECT id::text FROM lark_abee_group_todos WHERE app_id=?`, app).Scan(&ids).Error; err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	id = ids[0]
	if err := db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECKING',revision=1,locked_until=now()+interval '1 minute' WHERE id=?::uuid`, id).Error; err != nil {
		t.Fatal(err)
	}
	claimed, _, err := r.Load(ctx, id, "test", app)
	if err != nil {
		t.Fatal(err)
	}
	promoted, ok, err := r.PromotePrecheckedClaim(ctx, claimed, 120, origin, list)
	if err != nil || !ok || promoted.RecoveryTasklistGUID != list {
		t.Fatal(promoted, ok, err)
	}
	loaded, _, err := r.Load(ctx, id, "test", app)
	if err != nil || loaded.SourceURL != origin || loaded.RecoveryTasklistGUID != list {
		t.Fatal("index was not frozen with create", loaded, err)
	}
	if ok, err := r.UpdateLifecycle(ctx, id, "test", app, loaded.Revision, AbeeTodoLifecycleUpdate{Status: "CREATE_UNKNOWN"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if other, err := r.ClaimTasklistUnknownCreates(ctx, "test", "other-app", 10, 120); err != nil || len(other) != 0 {
		t.Fatal("cross-app claim", other, err)
	}
	var wg sync.WaitGroup
	count := 0
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, err := r.ClaimTasklistUnknownCreates(ctx, "test", app, 10, 120)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			count += len(rows)
			mu.Unlock()
			for _, row := range rows {
				if row.ID != id || row.RecoveryTasklistGUID != list || row.Status != "CREATE_UNKNOWN" || row.CreateToken != loaded.CreateToken {
					t.Error("claim changed frozen intent", row)
				}
			}
		}()
	}
	wg.Wait()
	if count != 1 {
		t.Fatalf("concurrent recovery claims=%d", count)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET status='CANCEL_PENDING',recovery_after=now()-interval '1 second' WHERE id=?::uuid`, id).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := r.ClaimTasklistUnknownCreates(ctx, "test", app, 10, 120)
	if err != nil || len(rows) != 1 || rows[0].Status != "CANCEL_PENDING" {
		t.Fatal("cancelled unknown not recoverable", rows, err)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET recovery_tasklist_guid=NULL,recovery_after=NULL WHERE id=?::uuid`, id).Error; err != nil {
		t.Fatal(err)
	}
	rows, err = r.ClaimTasklistUnknownCreates(ctx, "test", app, 10, 120)
	if err != nil || len(rows) != 0 {
		t.Fatal("old unindexed unknown was claimed", rows, err)
	}
}
