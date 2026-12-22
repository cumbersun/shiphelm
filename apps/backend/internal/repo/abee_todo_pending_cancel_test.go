package repo

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAbeeTodoPendingCancellationPostgresKeepsOriginalIntentAndAudit(t *testing.T) {
	for _, mode := range []string{"pending", "blocked", "remote", "unknown", "prechecking", "recalled", "stale_claim", "wrong_chat", "wrong_generation", "wrong_review", "deferred_review", "already_submitted", "unchanged_version", "active_edit"} {
		t.Run(mode, func(t *testing.T) {
			db := dailyTwoPhaseIntegrationDB(t)
			for _, name := range []string{"group_todo_runs", "group_todos", "group_todo_owners", "group_todo_run_links", "group_todo_precheck_block", "group_todo_prechecking", "group_todo_deleting", "group_todo_source_url", "group_todo_recovery_tasklist", "group_todo_due_at", "group_todo_object_reference", "group_todo_fulfilled", "group_todo_source_rechecks", "group_todo_edits", "group_todo_supplements"} {
				b, err := os.ReadFile("../../sql/migrations/add_lark_abee_" + name + ".sql")
				if err != nil {
					t.Fatal(err)
				}
				if err := db.Exec(string(b)).Error; err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Microsecond)
			const app, chat = "pending-cancel", "oc_cancel"
			members := NewAbeeGroupMembershipRepository(db)
			if _, err := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now.Add(-time.Hour)); err != nil {
				t.Fatal(err)
			}
			if _, err := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now); err != nil {
				t.Fatal(err)
			}
			runs, items := NewAbeeTodoRunRepository(db), NewAbeeTodoRepository(db)
			run := AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", WindowStart: now.Add(-30 * time.Minute), WindowEnd: now.Add(-20 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
			oldRun, err := runs.Freeze(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			row := AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", SourceMessageID: "om_cancel", SourceVersion: "v1", Summary: "整理日报核对清单", AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-19 * time.Minute), CreateAfter: now.Add(-9 * time.Minute)}
			submitted, err := items.SubmitReviewedRun(ctx, oldRun, "test", app, run.EvidenceDigest, strings.Repeat("c", 64), []AbeeTodoSubmission{{CandidateHandle: "original", Item: row}})
			if err != nil || len(submitted) != 1 {
				t.Fatal("original submission", err)
			}
			claims, err := items.ClaimSourceRechecks(ctx, AbeeTodoSourceRecheckScope{Environment: "test", AppID: app, ChatIDs: []string{chat}, Interval: time.Minute, MembershipMaxAge: 5 * time.Minute, Limit: 1})
			if err != nil || len(claims) != 1 {
				t.Fatal("source claim", err)
			}
			run.WindowStart, run.WindowEnd = now.Add(-time.Minute), now.Add(-time.Second)
			run.SourceEditMessageID, run.EvidenceDigest = row.SourceMessageID, strings.Repeat("d", 64)
			reviewRun, err := runs.Freeze(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			review := strings.Repeat("e", 64)
			if _, err := runs.RecordReview(ctx, reviewRun, "test", app, run.EvidenceDigest, review, "no_todo"); err != nil {
				t.Fatal(err)
			}
			claim, version := claims[0], "v2"
			id := submitted[0].ID
			switch mode {
			case "blocked":
				err = db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECK_BLOCKED',last_error_code='REVIEW_REFRESH_REQUIRED' WHERE id=?::uuid`, id).Error
			case "remote":
				err = db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid='existing-task' WHERE id=?::uuid`, id).Error
			case "unknown":
				err = db.Exec(`UPDATE lark_abee_group_todos SET status='CREATE_UNKNOWN' WHERE id=?::uuid`, id).Error
			case "prechecking":
				err = db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECKING',locked_until=now()+interval '1 minute' WHERE id=?::uuid`, id).Error
			case "recalled":
				err = db.Exec(`UPDATE lark_abee_group_todo_sources SET recalled_at=now()`).Error
			case "stale_claim":
				claim.Revision++
			case "wrong_chat":
				claim.ChatID = "oc_other"
			case "wrong_generation":
				claim.MembershipGeneration++
			case "wrong_review":
				review = strings.Repeat("f", 64)
			case "deferred_review":
				err = db.Exec(`UPDATE lark_abee_group_todo_runs SET review_disposition='deferred' WHERE id=?::uuid`, reviewRun).Error
			case "already_submitted":
				err = db.Exec(`UPDATE lark_abee_group_todo_runs SET review_disposition='ready',submitted_at=now() WHERE id=?::uuid`, reviewRun).Error
			case "unchanged_version":
				version = "v1"
			case "active_edit":
				err = db.Exec(`INSERT INTO lark_abee_group_todo_edits(item_id,run_id,environment,app_id,chat_id,source_message_id,source_version,membership_generation,evidence_digest,review_digest,before_value,after_value,item_revision,source_check_revision) VALUES (?::uuid,?::uuid,'test',?,?,'om_cancel','other-version',1,?,?, '{}'::jsonb,'{}'::jsonb,1,1)`, id, reviewRun, app, chat, run.EvidenceDigest, review).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			before, _, err := items.Load(ctx, id, "test", app)
			if err != nil {
				t.Fatal(err)
			}
			edit, err := items.CancelReviewedPendingSource(ctx, claim, id, reviewRun, version, run.EvidenceDigest, review, 5*time.Minute)
			allowed := mode == "pending" || mode == "blocked"
			if !allowed {
				if err == nil {
					t.Fatalf("unsafe %s cancellation accepted", mode)
				}
				after, _, e := items.Load(ctx, id, "test", app)
				if e != nil || !sameSourceEditBase(before, after) || before.Status != after.Status || before.Revision != after.Revision {
					t.Fatalf("rejected %s cancellation mutated original intent", mode)
				}
				return
			}
			if err != nil {
				t.Fatal("reviewed no_todo remained blocked", err)
			}
			after, _, err := items.Load(ctx, id, "test", app)
			if err != nil || after.Status != "CANCELLED" || after.CancelledAt == nil || after.SourceVersion != version || after.RunID != oldRun || after.CreateToken != before.CreateToken || after.SourceItemKey != before.SourceItemKey || after.TaskGUID != "" || after.LastErrorCode != "" || after.Revision != before.Revision+1 || edit.Status != "APPLIED" || edit.Before.Status != before.Status || edit.After.Status != "CANCELLED" {
				t.Fatalf("cancellation lost original identity/audit: after=%+v edit=%+v error=%v", after, edit, err)
			}
			var wg sync.WaitGroup
			for n := 0; n < 2; n++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					replay, err := items.CancelReviewedPendingSource(ctx, claim, id, reviewRun, version, run.EvidenceDigest, review, 5*time.Minute)
					if err != nil || replay.ID != edit.ID {
						t.Error("replay duplicated audit or changed intent", err)
					}
				}()
			}
			wg.Wait()
			var count int64
			if err := db.Table("lark_abee_group_todo_edits").Count(&count).Error; err != nil || count != 1 {
				t.Fatal("cancellation did not persist exactly one audit", count, err)
			}
			if due, err := items.ClaimDue(ctx, "test", app, 1, 120, "campaign"); err != nil || len(due) != 0 {
				t.Fatal("cancelled source still dispatchable", err)
			}
			var recalled int64
			if err := db.Table("lark_abee_group_todo_sources").Where("recalled_at IS NOT NULL").Count(&recalled).Error; err != nil || recalled != 0 {
				t.Fatal("live edited message was falsely tombstoned", err)
			}
			proof, err := runs.Load(ctx, reviewRun, "test", app)
			if err != nil || proof.ReviewDisposition != "no_todo" || proof.SubmittedAt != nil {
				t.Fatal("no_todo review history was rewritten", err)
			}
		})
	}
}
