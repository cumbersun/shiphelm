package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

// A fresh independent review may reauthorize the same unchanged action after
// an old whole-window precheck failed. It must reuse the original item/key/
// create token. Only exactly unchanged actions retain their served buffer.
func TestTodoFreshReviewRebindsOnlyUndispatchedPrecheckFailure(t *testing.T) {
	for _, mode := range []string{"healthy", "unchanged", "awaiting_review", "reported_complete", "already_created", "owner_changed", "shortened_buffer", "quote_changed"} {
		t.Run(mode, func(t *testing.T) {
			db := tasklistPipelineDB(t)
			ctx := context.Background()
			runs, items := repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db)
			now := time.Now().UTC().Truncate(time.Second)
			oldAt := now.Add(-time.Hour)
			run := repo.AbeeTodoRun{Environment: "test", AppID: "review-refresh", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: oldAt.Add(-20 * time.Minute), WindowEnd: oldAt.Add(-10 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
			id, err := runs.Freeze(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			base := repo.AbeeTodoItem{Environment: run.Environment, AppID: run.AppID, ChatID: run.ChatID, MembershipGeneration: 3, RunKind: run.RunKind, DebugRunID: run.DebugRunID, SourceMessageID: "om_healthy", SourceVersion: "exact-old-version", Summary: "核对月桂字段", Description: "原委派", AssigneeOpenID: "ou_jory", DueDate: now.Add(24 * time.Hour).Format(time.DateOnly), RecognizedAt: oldAt, CreateAfter: oldAt.Add(10 * time.Minute)}
			sibling := base
			sibling.SourceMessageID = "om_done"
			sibling.AssigneeOpenID = "ou_rina"
			first, err := items.SubmitReviewedRun(ctx, id, run.Environment, run.AppID, run.EvidenceDigest, strings.Repeat("c", 64), []repo.AbeeTodoSubmission{{CandidateHandle: "one", EvidenceQuote: "请核对月桂字段", Item: base}, {CandidateHandle: "two", EvidenceQuote: "请核对另一份字段", Item: sibling}})
			if err != nil || len(first) != 2 {
				t.Fatal(err)
			}
			if err = db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECK_BLOCKED',last_error_code='PRECHECK_FAILED',revision=7,attempt_count=5 WHERE app_id=?`, run.AppID).Error; err != nil {
				t.Fatal(err)
			}
			var originalID string
			if err = db.Raw(`SELECT id::text FROM lark_abee_group_todos WHERE source_message_id='om_healthy'`).Scan(&originalID).Error; err != nil {
				t.Fatal(err)
			}
			if mode == "awaiting_review" {
				db.Exec(`UPDATE lark_abee_group_todos SET last_error_code='REVIEW_REFRESH_REQUIRED' WHERE id=?::uuid`, originalID)
			}
			if mode == "reported_complete" {
				db.Exec(`UPDATE lark_abee_group_todos SET last_error_code='PROGRESS_REPORTED_COMPLETE' WHERE id=?::uuid`, originalID)
			}
			if mode == "already_created" {
				db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid='11111111-1111-4111-8111-111111111111' WHERE id=?::uuid`, originalID)
			}
			before, _, err := items.Load(ctx, originalID, run.Environment, run.AppID)
			if err != nil {
				t.Fatal(err)
			}
			run.EvidenceDigest = strings.Repeat("d", 64)
			nextID, err := runs.Freeze(ctx, run)
			if err != nil {
				t.Fatal(err)
			}
			proposal := base
			proposal.Summary = "月桂字段核对"
			proposal.RecognizedAt = now
			proposal.CreateAfter = now.Add(10 * time.Minute)
			if mode == "unchanged" || mode == "awaiting_review" {
				proposal.Summary = base.Summary
			}
			quote := "请核对月桂字段"
			switch mode {
			case "owner_changed":
				proposal.AssigneeOpenID = "ou_other"
			case "shortened_buffer":
				proposal.CreateAfter = now.Add(time.Minute)
			case "quote_changed":
				quote = "请修改全部字段"
			}
			approved := []repo.AbeeTodoSubmission{{CandidateHandle: "fresh-one", EvidenceQuote: quote, Item: proposal}}
			refreshed, err := items.SubmitReviewedRun(ctx, nextID, run.Environment, run.AppID, run.EvidenceDigest, strings.Repeat("e", 64), approved)
			after, _, loadErr := items.Load(ctx, originalID, run.Environment, run.AppID)
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if mode == "healthy" || mode == "unchanged" || mode == "awaiting_review" {
				expectedRecognized, expectedAfter := now, now.Add(10*time.Minute)
				if mode == "unchanged" || mode == "awaiting_review" {
					expectedRecognized, expectedAfter = before.RecognizedAt, before.CreateAfter
				}
				if err != nil || len(refreshed) != 1 || after.RunID != nextID || after.Status != "PENDING" || after.ID != before.ID || after.CreateToken != before.CreateToken || after.SourceItemKey != before.SourceItemKey || after.Revision <= before.Revision || after.AttemptCount != before.AttemptCount || !after.RecognizedAt.Equal(expectedRecognized) || !after.CreateAfter.Equal(expectedAfter) {
					t.Fatalf("fresh approval did not safely refresh original: err=%v returned=%d before=%+v after=%+v", err, len(refreshed), before, after)
				}
				loadedRun, loadRunErr := runs.Load(ctx, nextID, run.Environment, run.AppID)
				if loadRunErr != nil || !repo.AbeeTodoReviewMatchesItem(loadedRun, after) {
					t.Fatal("persisted review does not authorize its item", loadRunErr)
				}
				if mode == "unchanged" || mode == "awaiting_review" {
					for _, field := range []string{"owner", "summary", "source", "clock", "scope", "receipt"} {
						changed, changedRun := after, loadedRun
						switch field {
						case "owner":
							changed.AssigneeOpenID = "ou_other"
						case "summary":
							changed.Summary += "新增范围"
						case "source":
							changed.SourceVersion = "new-version"
						case "clock":
							changed.CreateAfter = changed.CreateAfter.Add(-time.Minute)
						case "scope":
							changedRun.ChatID = "oc_other"
						case "receipt":
							changedRun.ResourcePartition = "{}"
						}
						if repo.AbeeTodoReviewMatchesItem(changedRun, changed) {
							t.Fatal("continuity accepted changed", field)
						}
					}
				}
				again, e := items.SubmitReviewedRun(ctx, nextID, run.Environment, run.AppID, run.EvidenceDigest, strings.Repeat("e", 64), approved)
				if e != nil || len(again) != 1 || again[0].ID != originalID {
					t.Fatal("refresh replay not idempotent", e)
				}
			} else if after.RunID != before.RunID || after.Status != before.Status || after.CreateToken != before.CreateToken || after.Revision != before.Revision {
				t.Fatalf("unsafe refresh mode=%s err=%v", mode, err)
			}
			var count int64
			db.Raw(`SELECT count(*) FROM lark_abee_group_todos`).Scan(&count)
			if count != 2 {
				t.Fatal("duplicated original or sibling", count)
			}
			var untouched string
			db.Raw(`SELECT status FROM lark_abee_group_todos WHERE source_message_id='om_done'`).Scan(&untouched)
			if untouched != "PRECHECK_BLOCKED" {
				t.Fatal("fresh healthy approval changed completed sibling")
			}
		})
	}
}

func TestTodoReviewRefreshQueuedOnlyAfterDurableBlock(t *testing.T) {
	for _, stale := range []bool{false, true} {
		item := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "app", Status: "PRECHECKING", Revision: 1}
		store := &abeeTodoCreateStoreFake{item: item}
		if stale {
			store.item.Revision++
		}
		sender := &abeeTodoTaskCreatorFake{}
		calls := 0
		err := &abeeTodoPrecheckRefreshRequest{cause: errAbeeTodoReviewedEvidenceChanged, queue: func(context.Context) error {
			if !store.blocked {
				t.Fatal("recognition retry raced ahead of durable precheck failure")
			}
			calls++
			return nil
		}}
		_, e := RunAbeeTodoClaimedCreate(context.Background(), store, sender, item, func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return AbeeTodoEvidence{}, err }, "applink.larksuite.com", 120)
		if e == nil || sender.calls != 0 {
			t.Fatal("failed review reached remote create")
		}
		if (!stale && calls != 1) || (stale && calls != 0) {
			t.Fatalf("after-block retry calls=%d stale=%t", calls, stale)
		}
	}
}

type todoRefreshRecorder struct {
	calls    int
	scope    repo.AbeeTodoResourceRetry
	failures map[string]string
}

func (r *todoRefreshRecorder) RecordResourceFailures(_ context.Context, s repo.AbeeTodoResourceRetry, f map[string]string) error {
	r.calls++
	r.scope = s
	r.failures = f
	return nil
}

func TestTodoPrecheckRefreshQueuesExactOriginalScopeWithoutTaskWrite(t *testing.T) {
	now := time.Now()
	submitted := now
	run := repo.AbeeTodoRun{ID: "run", Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: now.Add(-20 * time.Minute), WindowEnd: now.Add(-10 * time.Minute), ReviewDisposition: "ready", ReviewedAt: now, SubmittedAt: &submitted}
	item := repo.AbeeTodoItem{RunID: run.ID, Environment: run.Environment, AppID: run.AppID, ChatID: run.ChatID, MembershipGeneration: 3, RunKind: run.RunKind, DebugRunID: run.DebugRunID, SourceMessageID: "om_healthy", Status: "PRECHECKING", RecognizedAt: now}
	r := &todoRefreshRecorder{}
	if err := queueAbeeTodoPrecheckRefresh(context.Background(), item, abeeTodoPreflightRun{run}, r); err != nil {
		t.Fatal(err)
	}
	if r.calls != 1 || r.scope.ChatID != item.ChatID || !r.scope.WindowEnd.Equal(run.WindowEnd) || r.scope.DebugRunID != run.DebugRunID || r.failures[item.SourceMessageID] != "PRECHECK_EVIDENCE_CHANGED" || len(r.failures) != 1 {
		t.Fatal("refresh widened or lost the original source scope")
	}
	item.TaskGUID = "already-dispatched"
	if err := queueAbeeTodoPrecheckRefresh(context.Background(), item, abeeTodoPreflightRun{run}, r); err == nil || r.calls != 1 {
		t.Fatal("remote task was queued for re-creation")
	}
	item.TaskGUID = ""
	run.ChatID = "oc_other"
	if err := queueAbeeTodoPrecheckRefresh(context.Background(), item, abeeTodoPreflightRun{run}, r); err == nil || r.calls != 1 {
		t.Fatal("cross-group run queued refresh")
	}
}
