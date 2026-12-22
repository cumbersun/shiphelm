package repo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestExistingSupplementPostgresAtomicSameGUIDAndBuffer(t *testing.T) {
	for _, future := range []bool{false, true} {
		t.Run(map[bool]string{false: "due", true: "buffer"}[future], func(t *testing.T) {
			db := dailyTwoPhaseIntegrationDB(t)
			for _, n := range []string{"group_todo_runs", "group_todos", "group_todo_owners", "group_todo_run_links", "group_todo_precheck_block", "group_todo_prechecking", "group_todo_deleting", "group_todo_source_url", "group_todo_recovery_tasklist", "group_todo_due_at", "group_todo_object_reference", "group_todo_fulfilled", "group_todo_source_rechecks", "group_todo_edits", "group_todo_supplements"} {
				b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + n + ".sql")
				if e != nil {
					t.Fatal(e)
				}
				if e = db.Exec(string(b)).Error; e != nil {
					t.Fatalf("migration %s: %v", n, e)
				}
			}
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Microsecond)
			app, chat := "sup-test", "oc_sup"
			members := NewAbeeGroupMembershipRepository(db)
			for _, at := range []time.Time{now.Add(-3 * time.Hour), now} {
				if _, e := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, at); e != nil {
					t.Fatal(e)
				}
			}
			runs := NewAbeeTodoRunRepository(db)
			store := NewAbeeTodoRepository(db)
			frozen := AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "daily", WindowStart: now.Add(-2 * time.Hour), WindowEnd: now.Add(-time.Hour), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
			originalRun, e := runs.Freeze(ctx, frozen)
			if e != nil {
				t.Fatal(e)
			}
			old := AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "daily", SourceMessageID: "om_original", SourceVersion: "v1", Summary: "约一场核对会", Description: "原安排", AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-50 * time.Minute), CreateAfter: now.Add(-40 * time.Minute)}
			rows, e := store.SubmitReviewedRun(ctx, originalRun, "test", app, frozen.EvidenceDigest, strings.Repeat("c", 64), []AbeeTodoSubmission{{CandidateHandle: "old", Item: old}})
			if e != nil || len(rows) != 1 {
				t.Fatal(e)
			}
			if e = db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid='guid-original',source_url=? WHERE id=?::uuid`, "https://applink.larksuite.com/client/chat/open?openChatId=oc_sup&position=1", rows[0].ID).Error; e != nil {
				t.Fatal(e)
			}
			before, _, e := store.Load(ctx, rows[0].ID, "test", app)
			if e != nil {
				t.Fatal(e)
			}
			recognized := now.Add(-11 * time.Minute)
			if future {
				recognized = now.Add(-9 * time.Minute)
			}
			proof, _ := json.Marshal(map[string]any{"chat_id": chat, "sources": []any{"om_follow"}, "context_sources": []any{"om_original"}})
			sum := sha256.Sum256(proof)
			digest := hex.EncodeToString(sum[:])
			frozen.WindowStart = now.Add(-25 * time.Minute)
			frozen.WindowEnd = now.Add(-12 * time.Minute)
			frozen.EvidenceDigest = digest
			rid, e := runs.Freeze(ctx, frozen)
			if e != nil {
				t.Fatal(e)
			}
			healthy := old
			healthy.SourceMessageID = "om_healthy"
			healthy.SourceVersion = "healthy-v1"
			healthy.Summary = "独立验收报告"
			healthy.RecognizedAt = recognized
			healthy.CreateAfter = recognized.Add(10 * time.Minute)
			update := AbeeTodoSupplementSubmission{UpdateHandle: "u1", TargetItemID: before.ID, TargetSourceMessageID: before.SourceMessageID, TargetSourceVersion: "v1", SourceMessageID: "om_follow", SourceVersion: "follow-v1", SourceSenderOpenID: "ou_owner", DescriptionAddition: "补充原文：参会人补上Jory", EvidenceJSON: proof, RecognizedAt: recognized, CreateAfter: recognized.Add(10 * time.Minute)}
			create := []AbeeTodoSubmission{{CandidateHandle: "healthy", Item: healthy}}
			got, e := store.SubmitReviewedRunWithSupplements(ctx, rid, "test", app, digest, strings.Repeat("d", 64), create, []AbeeTodoSupplementSubmission{update})
			if e != nil || len(got) != 1 {
				t.Fatalf("atomic submit %v", e)
			}
			if _, e = store.SubmitReviewedRunWithSupplements(ctx, rid, "test", app, digest, strings.Repeat("d", 64), create, []AbeeTodoSupplementSubmission{update}); e != nil {
				t.Fatalf("replay: %v", e)
			}
			unchanged, _, _ := store.Load(ctx, before.ID, "test", app)
			if unchanged.Description != before.Description {
				t.Fatal("staging wrote local Task before PATCH")
			}
			intent, e := store.ActiveSourceEdit(ctx, before.ID, "test", app)
			if e != nil || intent == nil || intent.MutationKind != "supplement" || intent.SourceVersion != "v1" || intent.After.TaskGUID != before.TaskGUID || !strings.Contains(intent.After.Description, "参会人补上Jory") {
				t.Fatalf("intent=%+v err=%v", intent, e)
			}
			if !bytes.Equal(intent.SupplementEvidence, proof) || intent.SupplementEvidenceLegacy {
				t.Fatal("approved evidence bytes changed during JSONB persistence")
			}
			if normal, e := store.SourceEditForVersion(ctx, before.ID, "test", app, "v1"); e != nil || normal != nil {
				t.Fatal("follow-up was misclassified as original message edit")
			}
			busyRun := frozen
			busyRun.WindowEnd = busyRun.WindowEnd.Add(2 * time.Second)
			busyID, err := runs.Freeze(ctx, busyRun)
			if err != nil {
				t.Fatal(err)
			}
			busyUpdate := update
			busyUpdate.SourceMessageID = "om_second_follow"
			busyUpdate.UpdateHandle = "u2"
			other := healthy
			other.SourceMessageID = "om_independent_busy"
			other.SourceVersion = "other-v1"
			if got, err := store.SubmitReviewedRunWithSupplements(ctx, busyID, "test", app, digest, strings.Repeat("f", 64), []AbeeTodoSubmission{{CandidateHandle: "other", Item: other}}, []AbeeTodoSupplementSubmission{busyUpdate}); err != nil || len(got) != 1 {
				t.Fatalf("busy target blocked independent Task: %v", err)
			}
			var deferred int64
			db.Table("lark_abee_group_todo_edits").Where("item_id=?::uuid AND status='DEFERRED' AND last_error_code='TARGET_MUTATION_BUSY'", before.ID).Count(&deferred)
			if deferred != 1 {
				t.Fatal("busy mutation lost its precise intermediate state")
			}
			checks, e := store.ClaimSourceRechecks(ctx, AbeeTodoSourceRecheckScope{Environment: "test", AppID: app, ChatIDs: []string{chat}, Interval: time.Minute, MembershipMaxAge: 5 * time.Minute, Limit: 10})
			if e != nil {
				t.Fatal(e)
			}
			var claim AbeeTodoSourceRecheck
			for _, c := range checks {
				if c.SourceMessageID == before.SourceMessageID {
					claim = c
				}
			}
			claimed, ok, e := store.ClaimSourceEdit(ctx, intent.ID, claim, 5*time.Minute)
			if e != nil {
				t.Fatal(e)
			}
			if future {
				if ok {
					t.Fatal("claimed before complete buffer")
				}
				return
			}
			if !ok {
				t.Fatal("due supplement not claimed")
			}
			if ok, e = store.MarkSourceEditDispatch(ctx, claimed, 5*time.Minute); e != nil || !ok {
				t.Fatalf("dispatch: %v", e)
			}
			// The business-layer fake-HTTP test separately requires matching remote GET.
			if ok, e = store.FinishSourceEdit(ctx, claimed, 5*time.Minute); e != nil || !ok {
				t.Fatalf("finish: %v", e)
			}
			after, _, _ := store.Load(ctx, before.ID, "test", app)
			if after.TaskGUID != before.TaskGUID || after.SourceVersion != before.SourceVersion || after.RunID != before.RunID || after.Summary != before.Summary || after.AssigneeOpenID != before.AssigneeOpenID || after.DueDate != before.DueDate || after.Description == before.Description {
				t.Fatal("append changed original identity or lost content")
			}
			// The same authored follow-up regrouped into a new run cannot append twice.
			frozen.WindowEnd = frozen.WindowEnd.Add(time.Second)
			rerun, err := runs.Freeze(ctx, frozen)
			if err != nil {
				t.Fatal(err)
			}
			update.UpdateHandle = "another-local-handle"
			if _, err = store.SubmitReviewedRunWithSupplements(ctx, rerun, "test", app, digest, strings.Repeat("e", 64), nil, []AbeeTodoSupplementSubmission{update}); err != nil {
				t.Fatalf("regrouped replay: %v", err)
			}
			var mutationCount int64
			db.Table("lark_abee_group_todo_edits").Where("item_id = ?::uuid", before.ID).Count(&mutationCount)
			if mutationCount != 2 {
				t.Fatalf("replay made %d mutations", mutationCount)
			}
			var count int64
			db.Table("lark_abee_group_todos").Count(&count)
			if count != 3 {
				t.Fatalf("supplement created extra task: %d", count)
			}
		})
	}
}
