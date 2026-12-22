package repo

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoPendingSourceEditRequeuesSameItemWithFreshBuffer(t *testing.T) {
	for _, state := range []string{"PENDING", "PRECHECK_BLOCKED"} {
		t.Run(state, func(t *testing.T) {
			db := dailyTwoPhaseIntegrationDB(t)
			for _, name := range []string{"group_todo_runs", "group_todos", "group_todo_owners", "group_todo_run_links", "group_todo_precheck_block", "group_todo_prechecking", "group_todo_deleting", "group_todo_source_url", "group_todo_recovery_tasklist", "group_todo_due_at", "group_todo_object_reference", "group_todo_fulfilled", "group_todo_source_rechecks", "group_todo_edits", "group_todo_supplements"} {
				b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + name + ".sql")
				if e != nil {
					t.Fatal(e)
				}
				if e = db.Exec(string(b)).Error; e != nil {
					t.Fatal(e)
				}
			}
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Microsecond)
			app, chat := "pending-edit", "oc_edit"
			members := NewAbeeGroupMembershipRepository(db)
			_, _ = members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now.Add(-time.Hour))
			_, err := members.ApplyCompleteSnapshot(ctx, "test", app, []string{chat}, now)
			if err != nil {
				t.Fatal(err)
			}
			runs, items := NewAbeeTodoRunRepository(db), NewAbeeTodoRepository(db)
			run := AbeeTodoRun{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", WindowStart: now.Add(-30 * time.Minute), WindowEnd: now.Add(-20 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
			oldRun, err := runs.Freeze(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			item := AbeeTodoItem{Environment: "test", AppID: app, ChatID: chat, MembershipGeneration: 1, RunKind: "debug", DebugRunID: "campaign", SourceMessageID: "om_edit", SourceVersion: "v1", Summary: "提交列表验收记录", Description: "仅列表", AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-19 * time.Minute), CreateAfter: now.Add(-9 * time.Minute)}
			rows, err := items.SubmitReviewedRun(ctx, oldRun, "test", app, run.EvidenceDigest, strings.Repeat("c", 64), []AbeeTodoSubmission{{CandidateHandle: "old", Item: item}})
			if err != nil || len(rows) != 1 {
				t.Fatal(err)
			}
			if state == "PRECHECK_BLOCKED" {
				if e := db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECK_BLOCKED',last_error_code='PRECHECK_FAILED' WHERE id=?::uuid`, rows[0].ID).Error; e != nil {
					t.Fatal(e)
				}
			}
			if e := db.Exec(`UPDATE lark_abee_group_todos SET source_url=? WHERE id=?::uuid`, "https://applink.larksuite.com/client/chat/open?openChatId=oc_edit&position=1", rows[0].ID).Error; e != nil {
				t.Fatal(e)
			}
			before, _, err := items.Load(ctx, rows[0].ID, "test", app)
			if err != nil {
				t.Fatal(err)
			}
			claims, err := items.ClaimSourceRechecks(ctx, AbeeTodoSourceRecheckScope{Environment: "test", AppID: app, ChatIDs: []string{chat}, Interval: time.Minute, MembershipMaxAge: 5 * time.Minute, Limit: 1})
			if err != nil || len(claims) != 1 {
				t.Fatal(err)
			}
			run.WindowStart = now.Add(-time.Minute)
			run.WindowEnd = now.Add(-time.Second)
			run.EvidenceDigest = strings.Repeat("d", 64)
			run.SourceEditMessageID = item.SourceMessageID
			nextRun, err := runs.Freeze(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			proposal := before
			proposal.SourceVersion = "v2"
			proposal.Summary = "提交详情验收记录"
			proposal.Description = "仅详情，不含列表"
			proposal.DueDate = now.AddDate(0, 0, 2).Format(time.DateOnly)
			proposal.RecognizedAt = now
			proposal.CreateAfter = now.Add(10 * time.Minute)
			submission := AbeeTodoSubmission{CandidateHandle: "latest", EvidenceQuote: "只覆盖详情页", Item: proposal}
			// Failed edits must not commit either a run receipt or a replacement.
			for _, mode := range []string{"owner", "buffer", "stale_claim", "unknown", "prechecking", "cancelled", "recalled"} {
				bad, claim := submission, claims[0]
				switch mode {
				case "owner":
					bad.Item.AssigneeOpenID = "ou_other"
				case "buffer":
					bad.Item.CreateAfter = now.Add(time.Minute)
				case "stale_claim":
					claim.Revision++
				case "unknown":
					err = db.Exec(`UPDATE lark_abee_group_todos SET status='CREATE_UNKNOWN' WHERE id=?::uuid`, before.ID).Error
				case "prechecking":
					err = db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECKING',locked_until=now()+interval '2 minutes' WHERE id=?::uuid`, before.ID).Error
				case "cancelled":
					err = db.Exec(`UPDATE lark_abee_group_todos SET status='CANCELLED',cancelled_at=now() WHERE id=?::uuid`, before.ID).Error
				case "recalled":
					err = db.Exec(`UPDATE lark_abee_group_todo_sources SET recalled_at=now()`).Error
				}
				if err != nil {
					t.Fatal(err)
				}
				if _, e := items.StageSourceEdit(ctx, claim, nextRun, run.EvidenceDigest, strings.Repeat("e", 64), bad, 5*time.Minute); e == nil {
					t.Fatalf("unsafe %s edit accepted", mode)
				}
				current, _, e := items.Load(ctx, before.ID, "test", app)
				if e != nil || current.SourceVersion != before.SourceVersion || current.CreateToken != before.CreateToken {
					t.Fatalf("failed edit changed item: %s %v", mode, e)
				}
				check, e := runs.Load(ctx, nextRun, "test", app)
				if e != nil || check.SubmittedAt != nil {
					t.Fatalf("failed edit committed review: %s %v", mode, e)
				}
				if e = db.Exec(`UPDATE lark_abee_group_todos SET status=?,locked_until=NULL,cancelled_at=NULL WHERE id=?::uuid`, before.Status, before.ID).Error; e != nil {
					t.Fatal(e)
				}
				if e = db.Exec(`UPDATE lark_abee_group_todo_sources SET recalled_at=NULL`).Error; e != nil {
					t.Fatal(e)
				}
			}
			edit, err := items.StageSourceEdit(ctx, claims[0], nextRun, run.EvidenceDigest, strings.Repeat("e", 64), submission, 5*time.Minute)
			if err != nil {
				t.Fatalf("reviewed pending edit remained stuck: %v", err)
			}
			after, _, err := items.Load(ctx, before.ID, "test", app)
			if err != nil {
				t.Fatal(err)
			}
			if edit.Status != "APPLIED" || after.ID != before.ID || after.CreateToken != before.CreateToken || after.TaskGUID != "" || after.SourceURL != "" || after.Status != "PENDING" || after.SourceVersion != "v2" || after.Summary != proposal.Summary || after.Description != proposal.Description || after.DueDate != proposal.DueDate || after.RunID != nextRun || !after.CreateAfter.Equal(proposal.CreateAfter) || after.LastErrorCode != "" {
				t.Fatalf("not atomic same-item refresh: edit=%s after=%+v", edit.Status, after)
			}
			if due, e := items.ClaimDue(ctx, "test", app, 1, 120, "campaign"); e != nil || len(due) != 0 {
				t.Fatalf("fresh buffer skipped: %d %v", len(due), e)
			}
			claimed := after
			claimed.Status = "PRECHECKING"
			if ok, e := runs.PendingSourceEditAuthorized(ctx, claimed); e != nil || !ok {
				t.Fatalf("audited creation rejected: %v", e)
			}
			for _, mode := range []string{"token", "version", "deadline", "buffer", "guid"} {
				bad := claimed
				switch mode {
				case "token":
					bad.CreateToken = "other-token"
				case "version":
					bad.SourceVersion = "v3"
				case "deadline":
					bad.DueDate = now.AddDate(0, 0, 3).Format(time.DateOnly)
				case "buffer":
					bad.CreateAfter = now.Add(time.Minute)
				case "guid":
					bad.TaskGUID = "already-sent"
				}
				if ok, e := runs.PendingSourceEditAuthorized(ctx, bad); e != nil || ok {
					t.Fatalf("forged %s creation accepted: %v", mode, e)
				}
			}
			if !after.RecognizedAt.Equal(now) || after.Revision <= before.Revision {
				t.Fatal("fresh independent review/buffer not preserved")
			}
			replay, e := items.StageSourceEdit(ctx, claims[0], nextRun, run.EvidenceDigest, strings.Repeat("e", 64), submission, 5*time.Minute)
			if e != nil || replay.ID != edit.ID {
				t.Fatal("replay duplicated or changed intent", e)
			}
			var count int64
			db.Table("lark_abee_group_todos").Count(&count)
			if count != 1 {
				t.Fatal("duplicate item", count)
			}
			loaded, e := runs.Load(ctx, nextRun, "test", app)
			if e != nil || loaded.SubmittedAt == nil || loaded.ReviewDisposition != "ready" {
				t.Fatal("review receipt not committed with local edit", e)
			}
		})
	}
}
