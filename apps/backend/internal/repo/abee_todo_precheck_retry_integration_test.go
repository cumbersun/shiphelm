package repo

import (
	"context"
	"github.com/google/uuid"
	"os"
	"testing"
	"time"
)

func TestAbeeTodoPrecheckRetryPostgresKeepsIntentAndExcludesSent(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	for _, name := range []string{"group_todos", "group_todo_owners", "group_todo_runs", "group_todo_run_links", "group_todo_precheck_block", "group_todo_prechecking", "group_todo_deleting", "group_todo_source_url", "group_todo_due_at", "group_todo_object_reference", "group_todo_fulfilled", "group_todo_recovery_tasklist"} {
		b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + name + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(name, e)
		}
	}
	ctx := context.Background()
	r := NewAbeeTodoRepository(db)
	app := "precheck-" + uuid.NewString()
	now := time.Now().UTC()
	var run string
	if e := db.Raw(`INSERT INTO lark_abee_group_todo_runs(environment,app_id,chat_id,membership_generation,run_kind,debug_run_id,window_start,window_end,evidence_digest,contract_digest,review_digest,review_disposition,reviewed_at,submitted_at) VALUES('test',?,'oc_retry',1,'debug','qc',?,?,repeat('a',64),repeat('b',64),repeat('c',64),'ready',?,?) RETURNING id::text`, app, now.Add(-time.Hour), now.Add(-55*time.Minute), now.Add(-50*time.Minute), now.Add(-50*time.Minute)).Scan(&run).Error; e != nil {
		t.Fatal(e)
	}
	ids := map[string]string{}
	for _, name := range []string{"retry", "healthy", "cooldown", "wrong-code", "unknown", "creating", "recalled", "unreviewed"} {
		item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_retry", SourceMessageID: "om_" + name, SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: 1, RunKind: "debug", DebugRunID: "qc", Summary: "核对", AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-50 * time.Minute), CreateAfter: now.Add(-40 * time.Minute)}
		if ok, e := r.Enqueue(ctx, item); e != nil || !ok {
			t.Fatal(name, ok, e)
		}
		var id string
		if e := db.Raw(`SELECT id::text FROM lark_abee_group_todos WHERE app_id=? AND source_message_id=?`, app, item.SourceMessageID).Scan(&id).Error; e != nil {
			t.Fatal(e)
		}
		ids[name] = id
		if name != "unreviewed" {
			if e := db.Exec(`UPDATE lark_abee_group_todos SET run_id=?::uuid WHERE id=?::uuid`, run, id).Error; e != nil {
				t.Fatal(e)
			}
		}
		if name != "healthy" {
			status, code := "PRECHECK_BLOCKED", "PRECHECK_FAILED"
			if name == "unknown" {
				status = "CREATE_UNKNOWN"
			}
			if name == "creating" {
				status = "CREATING"
			}
			if name == "wrong-code" {
				code = "PROGRESS_REPORTED_COMPLETE"
			}
			if e := db.Exec(`UPDATE lark_abee_group_todos SET status=?,last_error_code=?,attempt_count=2,revision=3,locked_until=CASE WHEN ?='CREATING' THEN now()+interval '2 minutes' ELSE NULL END,updated_at=now()-interval '1 hour' WHERE id=?::uuid`, status, code, status, id).Error; e != nil {
				t.Fatal(e)
			}
		}
	}
	if e := db.Exec(`UPDATE lark_abee_group_todos SET updated_at=now() WHERE id=?::uuid`, ids["cooldown"]).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Exec(`UPDATE lark_abee_group_todo_sources SET recalled_at=now() WHERE app_id=? AND source_message_id='om_recalled'`, app).Error; e != nil {
		t.Fatal(e)
	}
	original, _, e := r.Load(ctx, ids["retry"], "test", app)
	if e != nil {
		t.Fatal(e)
	}
	first, e := r.ClaimDue(ctx, "test", app, 1, 120, "qc")
	if e != nil || len(first) != 1 || first[0].ID != ids["healthy"] {
		t.Fatalf("healthy=%+v err=%v", first, e)
	}
	claims, e := r.ClaimDue(ctx, "test", app, 10, 120, "qc")
	if e != nil || len(claims) != 1 || claims[0].ID != original.ID {
		t.Fatalf("retry=%+v err=%v", claims, e)
	}
	got := claims[0]
	if got.CreateToken != original.CreateToken || got.SourceVersion != original.SourceVersion || got.RunID != original.RunID || got.Status != "PRECHECKING" || got.Revision != original.Revision+1 || got.AttemptCount != original.AttemptCount+1 {
		t.Fatalf("intent changed")
	}
	if ok, e := r.BlockUnsentClaim(ctx, got, "PRECHECK_FAILED"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	if again, e := r.ClaimDue(ctx, "test", app, 10, 120, "qc"); e != nil || len(again) != 0 {
		t.Fatalf("immediate retry or unsafe state: %+v %v", again, e)
	}
}
