package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	"os"
	"strings"
	"testing"
	"time"
)

type todoCoordinateStoreFake struct{ calls int }

func (f *todoCoordinateStoreFake) ObserveMessage(context.Context, string, string, string, string, string, time.Time, time.Duration) error {
	f.calls++
	return nil
}
func TestTodoCoordinateObserverScopesAndComposes(t *testing.T) {
	start := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	end := start.Add(30 * time.Minute)
	for _, mode := range []string{"valid", "outside_chat", "private", "outside_time", "app_sender", "prior_error"} {
		t.Run(mode, func(t *testing.T) {
			store := &todoCoordinateStoreFake{}
			priorCalls := 0
			var priorErr error
			if mode == "prior_error" {
				priorErr = errors.New("daily unavailable")
			}
			obs := newAbeeTodoMessageObserver(func(context.Context, *channeltypes.NormalizedMessage) error { priorCalls++; return priorErr }, store, "test", "app", []string{"oc_group"}, start, end, time.Minute)
			m := &channeltypes.NormalizedMessage{ChatID: "oc_group", ChatType: "group", MessageID: "om_reply", UserID: "ou_author", CreateTimeMs: start.Add(time.Minute).UnixMilli()}
			switch mode {
			case "outside_chat":
				m.ChatID = "oc_other"
			case "private":
				m.ChatType = "p2p"
			case "outside_time":
				m.CreateTimeMs = end.UnixMilli()
			case "app_sender":
				m.UserID = "cli_bot"
			}
			err := obs(context.Background(), m)
			want := 0
			if mode == "valid" || mode == "prior_error" {
				want = 1
			}
			if store.calls != want || priorCalls != 1 || !errors.Is(err, priorErr) {
				t.Fatalf("mode %s calls=%d prior=%d err=%v", mode, store.calls, priorCalls, err)
			}
		})
	}
}

func TestTodoLateCoordinatesUseOriginalWindowAndFiniteRetry(t *testing.T) {
	db := tasklistPipelineDB(t)
	for _, name := range []string{"add_lark_abee_group_memberships.sql", "add_lark_abee_daily_message_index.sql", "add_lark_abee_group_todo_resource_retries.sql", "add_lark_abee_group_todo_edits.sql", "add_lark_abee_group_todo_supplements.sql"} {
		b, e := os.ReadFile("../../sql/migrations/" + name)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(e)
		}
	}
	ctx := context.Background()
	store := repo.NewAbeeTodoThreadRepository(db)
	runs := repo.NewAbeeTodoRunRepository(db)
	start := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	end := start.Add(10 * time.Minute)
	contract := strings.Repeat("b", 64)
	if e := db.Exec(`INSERT INTO lark_abee_group_memberships(environment,app_id,chat_id,state,first_seen_at,joined_at,last_observed_at,generation)VALUES('test','app','oc_group','joined',?,?,now(),3)`, start.Add(-time.Hour), start.Add(-time.Hour)).Error; e != nil {
		t.Fatal(e)
	}
	if e := db.Exec(`INSERT INTO lark_abee_group_membership_refreshes VALUES('test','app',now())`).Error; e != nil {
		t.Fatal(e)
	}
	rid, e := runs.Freeze(ctx, repo.AbeeTodoRun{Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end, EvidenceDigest: strings.Repeat("a", 64), ContractDigest: contract})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("UPDATE lark_abee_group_todo_runs SET review_disposition='no_todo',review_digest=?,reviewed_at=now() WHERE id=?::uuid", contract, rid).Error; e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"om_seen", "om_late", "om_held", "om_exhausted", "om_unknown"} {
		if e = store.ObserveMessage(ctx, "test", "app", "oc_group", id, "ou_author", start.Add(time.Minute), time.Minute); e != nil {
			t.Fatal(e)
		}
	}
	// A same-scope receipt already includes om_seen; it must not be inferred again.
	if e = db.Exec(`UPDATE lark_abee_group_todo_runs SET resource_partition='{"collected_source_handles":["om_seen"]}'`).Error; e != nil {
		t.Fatal(e)
	}
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	if e = store.RecordResourceFailures(ctx, scope, map[string]string{"om_held": repo.AbeeTodoAwaitingClarification, "om_exhausted": repo.AbeeTodoInferenceBudgetExhausted}); e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(`UPDATE lark_abee_group_todo_resource_retries SET attempt_count=4,source_attempts='{"om_exhausted":4,"om_held":4}'`).Error; e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(`INSERT INTO lark_abee_group_todos(environment,app_id,chat_id,source_message_id,source_item_key,source_version,membership_generation,run_kind,debug_run_id,summary,assignee_open_id,due_date,recognized_at,create_after,status)VALUES('test','app','oc_group','om_unknown','one','v1',3,'debug','qc','unknown','ou_owner',current_date,now(),now(),'CREATE_UNKNOWN')`).Error; e != nil {
		t.Fatal(e)
	}
	if e = store.QueueLateMessageCoordinates(ctx, "test", "app", "debug", "qc", []string{"oc_group"}, time.Minute); e != nil {
		t.Fatal(e)
	}
	claim, e := store.ClaimResourceRetry(ctx, "test", "app", "debug", "qc", []string{"oc_group"})
	if e != nil || claim == nil || len(claim.SourceIDs()) != 1 || claim.SourceIDs()[0] != "om_late" {
		t.Fatalf("late source not isolated: %+v %v", claim, e)
	}
	if e = store.FinishResourceRetry(ctx, *claim, nil, true); e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 2; n++ {
		if e = store.QueueLateMessageCoordinates(ctx, "test", "app", "debug", "qc", []string{"oc_group"}, time.Minute); e != nil {
			t.Fatal(e)
		}
		db.Exec("UPDATE lark_abee_group_todo_resource_retries SET next_retry_at=now()")
		if again, e := store.ClaimResourceRetry(ctx, "test", "app", "debug", "qc", []string{"oc_group"}); e != nil || again != nil {
			t.Fatalf("observation replay reset prior budget: %+v %v", again, e)
		}
	}
	if e = store.ObserveMessage(ctx, "test", "app", "oc_other", "om_foreign", "ou_author", start.Add(time.Minute), time.Minute); e != nil {
		t.Fatal(e)
	}
	ids, e := store.WindowMessageIDs(ctx, "test", "app", "oc_other", start, end)
	if e != nil || len(ids) != 0 {
		t.Fatal("unjoined observation escaped scope", ids, e)
	}
	// Stale membership must surface a retryable observation failure, not lose the event.
	db.Exec("UPDATE lark_abee_group_membership_refreshes SET refreshed_at=now()-interval '1 hour'")
	if e = store.ObserveMessage(ctx, "test", "app", "oc_group", "om_stale", "ou_author", start.Add(time.Minute), time.Minute); e == nil {
		t.Fatal("stale membership silently lost event")
	}
	db.Exec("UPDATE lark_abee_group_membership_refreshes SET refreshed_at=now()")
	// Leaving/rejoining cannot inherit the old generation's unprocessed coordinates.
	if e = db.Exec("UPDATE lark_abee_group_memberships SET generation=4,joined_at=now(),last_observed_at=now()").Error; e != nil {
		t.Fatal(e)
	}
	if e = store.ObserveMessage(ctx, "test", "app", "oc_group", "om_before_join", "ou_author", start.Add(time.Minute), time.Minute); e != nil {
		t.Fatal(e)
	}
	ids, e = store.WindowMessageIDs(ctx, "test", "app", "oc_group", start, end)
	if e != nil || len(ids) != 5 {
		t.Fatal("old membership observation was inserted", ids, e)
	}
	var count int
	db.Raw("SELECT inference_attempt_count FROM lark_abee_group_todo_runs WHERE id=?::uuid", rid).Scan(&count)
	if count != 0 {
		t.Fatal("old empty receipt was reset")
	}
}
