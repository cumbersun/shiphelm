package logic

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestTodoRevisionWindowNeedsDurableOriginalRetry(t *testing.T) {
	db := tasklistPipelineDB(t)
	ctx := context.Background()
	b, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(b)).Error; err != nil {
		t.Fatal(err)
	}
	threads := repo.NewAbeeTodoThreadRepository(db)
	runs := repo.NewAbeeTodoRunRepository(db)
	items := repo.NewAbeeTodoRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	oldStart, oldEnd := now.Add(-2*time.Hour), now.Add(-time.Hour)
	created, updated := oldStart.Add(time.Minute), now.Add(-30*time.Minute)
	q := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "revision-proof", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: oldStart, WindowEnd: oldEnd}
	if err = threads.RecordResourceFailures(ctx, q, map[string]string{"om_rev": "SOURCE_CHANGED_AFTER_WINDOW"}); err != nil {
		t.Fatal(err)
	}
	claim, err := threads.ClaimResourceRetry(ctx, q.Environment, q.AppID, q.RunKind, q.DebugRunID, []string{q.ChatID})
	if err != nil || claim == nil {
		t.Fatal("missing original source claim", err)
	}
	run := repo.AbeeTodoRun{Environment: q.Environment, AppID: q.AppID, ChatID: q.ChatID, MembershipGeneration: 3, RunKind: q.RunKind, DebugRunID: q.DebugRunID, WindowStart: updated, WindowEnd: updated.Add(time.Second), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64), ResourcePartition: `{"retry_source_handles":["om_rev"],"retry_attempt":1}`}
	id, err := runs.Freeze(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	base := repo.AbeeTodoItem{Environment: q.Environment, AppID: q.AppID, ChatID: q.ChatID, MembershipGeneration: 3, RunKind: q.RunKind, DebugRunID: q.DebugRunID, SourceMessageID: "om_rev", SourceVersion: "exact-reviewed-version", Summary: "原消息新版说明", AssigneeOpenID: "ou_owner", DueDate: now.Add(time.Hour).Format(time.DateOnly), RecognizedAt: now, CreateAfter: now.Add(10 * time.Minute)}
	createdItems, err := items.SubmitReviewedRun(ctx, id, q.Environment, q.AppID, run.EvidenceDigest, strings.Repeat("c", 64), []repo.AbeeTodoSubmission{{CandidateHandle: "one", EvidenceQuote: "我来整理新版说明", Item: base}})
	if err != nil || len(createdItems) != 1 {
		t.Fatal(err)
	}
	item, _, err := items.Load(ctx, createdItems[0].ID, q.Environment, q.AppID)
	if err != nil {
		t.Fatal(err)
	}
	run, err = runs.Load(ctx, id, q.Environment, q.AppID)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"valid", "wrong_source", "wrong_generation", "wrong_campaign", "forged_campaign", "forged_window", "too_many_attempts", "not_submitted", "created_outside_original", "update_before_old_end"} {
		t.Run(mode, func(t *testing.T) {
			r, i, c, u := run, item, created, updated
			switch mode {
			case "wrong_source":
				i.SourceMessageID = "om_other"
			case "wrong_generation":
				i.MembershipGeneration++
			case "wrong_campaign":
				r.DebugRunID = "other"
			case "forged_campaign":
				r.DebugRunID, i.DebugRunID = "other", "other"
			case "forged_window":
				r.WindowStart = r.WindowStart.Add(time.Second)
				r.WindowEnd = r.WindowEnd.Add(time.Second)
				u = u.Add(time.Second)
			case "too_many_attempts":
				r.ResourcePartition = `{"retry_source_handles":["om_rev"],"retry_attempt":2}`
			case "not_submitted":
				r.ID = "11111111-1111-4111-8111-111111111111"
				i.RunID = r.ID
			case "created_outside_original":
				c = oldEnd
			case "update_before_old_end":
				u = oldEnd.Add(-time.Second)
			}
			ok, err := runs.AuthorizeSourceRevisionWindow(ctx, r, i, c, u)
			if mode == "valid" {
				if err != nil || !ok {
					t.Fatal("durable same-source retry refused", err)
				}
			} else if err == nil && ok {
				t.Fatal("unproven short window authorized", mode)
			}
		})
	}
}

type todoRecoveryParentLoader struct{ parent repo.AbeeTodoRun }

func (l todoRecoveryParentLoader) Load(context.Context, string, string, string) (repo.AbeeTodoRun, error) {
	return l.parent, nil
}
func TestTodoRecoveryParentCannotAuthorizeForeignOrUnreviewedActions(t *testing.T) {
	start, end := todoEvidenceWindow()
	parent := repo.AbeeTodoRun{ID: "parent", Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", ContractDigest: "contract", WindowStart: start, WindowEnd: end, ReviewDisposition: "deferred", ReviewDigest: strings.Repeat("a", 64), ResourcePartition: `{"collected_source_handles":["om_good","om_bad"],"review_source_failures":{"om_bad":"SOURCE_CHANGED_AFTER_WINDOW"}}`}
	child := parent
	child.ID = "child"
	child.WindowEnd = end.Add(time.Minute)
	e := AbeeTodoEvidence{Sources: []AbeeTodoEvidenceSource{{Handle: "om_good"}}}
	p := abeeTodoResourcePartition{RecoveryParentRunID: "parent", RetrySourceHandles: []string{"om_good"}}
	for _, mode := range []string{"valid", "self_parent", "foreign_chat", "parent_not_deferred", "not_smaller", "failed_action", "no_retry_scope"} {
		t.Run(mode, func(t *testing.T) {
			pa, ch, ev, part := parent, child, e, p
			switch mode {
			case "self_parent":
				part.RecoveryParentRunID = "child"
			case "foreign_chat":
				pa.ChatID = "oc_other"
			case "parent_not_deferred":
				pa.ReviewDisposition = "ready"
			case "not_smaller":
				ev.Sources = append(append([]AbeeTodoEvidenceSource{}, ev.Sources...), AbeeTodoEvidenceSource{Handle: "om_bad"})
			case "failed_action":
				ev.Sources = []AbeeTodoEvidenceSource{{Handle: "om_bad"}}
				part.RetrySourceHandles = []string{"om_bad"}
			case "no_retry_scope":
				part.RetrySourceHandles = nil
			}
			ok, err := authorizeAbeeTodoRecoveryWindow(context.Background(), todoRecoveryParentLoader{pa}, ch, repo.AbeeTodoItem{Environment: "test", AppID: "app"}, ev, part)
			if mode == "valid" {
				if err != nil || !ok {
					t.Fatal("legitimate smaller audited recovery refused", err)
				}
			} else if err == nil && ok {
				t.Fatal("unproven recovery authorized", mode)
			}
		})
	}
}
