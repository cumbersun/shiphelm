package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

type todoReviewRefreshWaitStore struct {
	*abeeTodoCreateStoreFake
	queued  bool
	waiting bool
}

func (s *todoReviewRefreshWaitStore) MarkReviewedRefreshQueued(_ context.Context, item repo.AbeeTodoItem) (bool, error) {
	if !s.queued || !s.blocked || s.item.Status != "PRECHECK_BLOCKED" {
		return false, errors.New("wait must follow durable block and successful queue")
	}
	s.waiting = true
	return true, nil
}
func TestTodoStaleReviewWaitsForItsQueuedReviewInsteadOfRepeatingReads(t *testing.T) {
	for _, queueFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "queued", true: "queue_failure_remains_retryable"}[queueFails], func(t *testing.T) {
			item := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "app", Status: "PRECHECKING", Revision: 1}
			s := &todoReviewRefreshWaitStore{abeeTodoCreateStoreFake: &abeeTodoCreateStoreFake{item: item}}
			err := &abeeTodoPrecheckRefreshRequest{cause: errAbeeTodoReviewedEvidenceChanged, queue: func(context.Context) error {
				if !s.blocked {
					t.Fatal("queue before block")
				}
				if queueFails {
					return errors.New("queue unavailable")
				}
				s.queued = true
				return nil
			}}
			sender := &abeeTodoTaskCreatorFake{}
			_, e := RunAbeeTodoClaimedCreate(context.Background(), s, sender, item, func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return AbeeTodoEvidence{}, err }, "applink.larksuite.com", 120)
			if e == nil || sender.calls != 0 || s.waiting == queueFails {
				t.Fatalf("stale evidence repeated reads or suppressed an unqueued retry: waiting=%t queue_failure=%t error=%v", s.waiting, queueFails, e)
			}
		})
	}
}
func TestTodoReviewWaitStillAllowsSafePendingSourceEdit(t *testing.T) {
	item := repo.AbeeTodoItem{Status: "PRECHECK_BLOCKED", LastErrorCode: "REVIEW_REFRESH_REQUIRED"}
	if !repo.PendingSourceEditEligible(item) {
		t.Fatal("queued-review wait stranded an undispatched source revision")
	}
	item.TaskGUID = "already-possible-remote"
	if repo.PendingSourceEditEligible(item) {
		t.Fatal("review wait authorized an existing remote Task to be created")
	}
}

func TestTodoQueuedReviewWaitPostgresDoesNotReclaimOrResetIntent(t *testing.T) {
	db := tasklistPipelineDB(t)
	ctx := context.Background()
	runs, items := repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	old := now.Add(-time.Hour)
	run := repo.AbeeTodoRun{Environment: "test", AppID: "review-wait-pg", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: old.Add(-20 * time.Minute), WindowEnd: old.Add(-10 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
	id, e := runs.Freeze(ctx, run)
	if e != nil {
		t.Fatal(e)
	}
	row := repo.AbeeTodoItem{Environment: run.Environment, AppID: run.AppID, ChatID: run.ChatID, MembershipGeneration: 3, RunKind: run.RunKind, DebugRunID: run.DebugRunID, SourceMessageID: "om_one", SourceVersion: "version", Summary: "整理核对表", AssigneeOpenID: "ou_owner", DueDate: now.Add(24 * time.Hour).Format(time.DateOnly), RecognizedAt: old, CreateAfter: old.Add(10 * time.Minute)}
	submitted, e := items.SubmitReviewedRun(ctx, id, run.Environment, run.AppID, run.EvidenceDigest, strings.Repeat("c", 64), []repo.AbeeTodoSubmission{{CandidateHandle: "c1", EvidenceQuote: "我来整理核对表", Item: row}})
	if e != nil || len(submitted) != 1 {
		t.Fatal("submission", e)
	}
	claims, e := items.ClaimDue(ctx, run.Environment, run.AppID, 1, 120, "campaign")
	if e != nil || len(claims) != 1 {
		t.Fatal("claim", e)
	}
	queued := false
	refresh := &abeeTodoPrecheckRefreshRequest{cause: errAbeeTodoReviewedEvidenceChanged, queue: func(context.Context) error { queued = true; return nil }}
	sender := &abeeTodoTaskCreatorFake{}
	_, e = RunAbeeTodoClaimedCreate(ctx, items, sender, claims[0], func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return AbeeTodoEvidence{}, refresh }, "applink.larksuite.com", 120)
	after, ok, readErr := items.Load(ctx, submitted[0].ID, run.Environment, run.AppID)
	if e == nil || !queued || sender.calls != 0 || readErr != nil || !ok || after.Status != "PRECHECK_BLOCKED" || after.LastErrorCode != repo.AbeeTodoReviewRefreshRequired || after.CreateToken != submitted[0].CreateToken || after.RunID != id || after.AttemptCount != 1 || !after.CreateAfter.Equal(submitted[0].CreateAfter) {
		t.Fatal("durable review wait lost original intent or clocks", e, readErr)
	}
	db.Exec(`UPDATE lark_abee_group_todos SET updated_at=now()-interval '1 hour' WHERE id=?::uuid`, after.ID)
	again, e := items.ClaimDue(ctx, run.Environment, run.AppID, 1, 120, "campaign")
	if e != nil || len(again) != 0 {
		t.Fatal("known stale window was read again instead of awaiting its review", e)
	}
}
