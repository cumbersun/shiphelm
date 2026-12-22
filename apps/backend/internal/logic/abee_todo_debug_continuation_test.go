package logic

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestTodoDebugContinuationIsFencedOnceAndDoesNotRefundBudgets(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	start := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	store := repo.NewAbeeTodoThreadRepository(db)
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_one": "TEST_REPAIR_GRANTED"}); err != nil {
		t.Fatal(err)
	}
	runs := repo.NewAbeeTodoRunRepository(db)
	original, err := runs.Freeze(ctx, repo.AbeeTodoRun{Environment: scope.Environment, AppID: scope.AppID, ChatID: scope.ChatID, MembershipGeneration: 3, RunKind: scope.RunKind, DebugRunID: scope.DebugRunID, WindowStart: scope.WindowStart, WindowEnd: scope.WindowEnd, EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	part, _ := json.Marshal(map[string]any{"retry_attempt": 4, "retry_source_handles": []string{"om_one"}})
	partial, err := runs.Freeze(ctx, repo.AbeeTodoRun{Environment: scope.Environment, AppID: scope.AppID, ChatID: scope.ChatID, MembershipGeneration: 3, RunKind: scope.RunKind, DebugRunID: scope.DebugRunID, WindowStart: scope.WindowStart, WindowEnd: scope.WindowEnd, EvidenceDigest: strings.Repeat("c", 64), ContractDigest: strings.Repeat("b", 64), ResourcePartition: string(part)})
	if err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE lark_abee_group_todo_runs SET inference_attempt_count=4,review_disposition='deferred',review_digest=?,reviewed_at=now() WHERE id=?::uuid", strings.Repeat("d", 64), original)
	db.Exec("UPDATE lark_abee_group_todo_runs SET inference_attempt_count=1 WHERE id=?::uuid", partial)
	db.Exec(`UPDATE lark_abee_group_todo_resource_retries SET attempt_count=4,source_attempts='{"om_one":4}',last_error_code='RETRY_BUDGET_EXHAUSTED',failure_history=failure_history || '{"_test_debug_repair":{"fix":"old-deployed-fix"}}'`)
	var retry string
	db.Raw("SELECT id FROM lark_abee_group_todo_resource_retries").Scan(&retry)
	in := repo.AbeeTodoDebugContinuation{AbeeTodoDebugRepair: repo.AbeeTodoDebugRepair{Environment: "test", AppID: scope.AppID, ChatID: scope.ChatID, Campaign: "qc", RetryID: retry, RunID: original, Fix: strings.Repeat("e", 40), Start: start.Add(-time.Hour), End: start.Add(3 * time.Hour), SourceIDs: []string{"om_one"}}, PartialRunID: partial, PartialEvidenceDigest: strings.Repeat("c", 64)}
	for _, mode := range []string{"prod", "expired", "wrong-sources", "wrong-evidence", "active", "unknown"} {
		next := in
		switch mode {
		case "prod":
			next.Environment = "prod"
		case "expired":
			next.End = start
		case "wrong-sources":
			next.SourceIDs = []string{"om_other"}
		case "wrong-evidence":
			next.PartialEvidenceDigest = strings.Repeat("f", 64)
		case "active":
			db.Exec("UPDATE lark_abee_group_todo_resource_retries SET locked_until=now()+interval '2 minutes'")
		case "unknown":
			db.Exec(`INSERT INTO lark_abee_group_todos(environment,app_id,chat_id,source_message_id,source_item_key,source_version,membership_generation,run_kind,debug_run_id,summary,assignee_open_id,due_date,recognized_at,create_after,status) VALUES('test','abee-dev','oc_group','om_one','one','v1',3,'debug','qc','existing','ou_owner',current_date,now(),now(),'CREATE_UNKNOWN')`)
		}
		if claim, err := store.RegisterDebugContinuation(ctx, next); claim != nil {
			t.Fatalf("unsafe continuation %s: %v", mode, err)
		}
		db.Exec("UPDATE lark_abee_group_todo_resource_retries SET locked_until=NULL")
		db.Exec("DELETE FROM lark_abee_group_todos")
	}
	var wg sync.WaitGroup
	claims := make(chan *repo.AbeeTodoResourceRetry, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := store.RegisterDebugContinuation(ctx, in)
			if err != nil {
				t.Error(err)
			}
			if c != nil {
				claims <- c
			}
		}()
	}
	wg.Wait()
	close(claims)
	if len(claims) != 1 {
		t.Fatal("continuation is not exactly once", len(claims))
	}
	registered := <-claims
	_ = registered
	claim, err := store.ClaimResourceRetry(ctx, "test", scope.AppID, "debug", "qc", []string{scope.ChatID})
	if err != nil || claim == nil {
		t.Fatal("normal worker did not consume explicit continuation", err)
	}
	if claim.AttemptCount != 4 || claim.ClaimToken == "" {
		t.Fatal("counter reset or missing fence", claim)
	}
	if err = store.RenewResourceRetryClaim(ctx, *claim); err != nil {
		t.Fatal(err)
	}
	if err = store.FinishResourceRetry(ctx, *claim, nil, true); err != nil {
		t.Fatal(err)
	}
	if c, _ := store.RegisterDebugContinuation(ctx, in); c != nil {
		t.Fatal("resolved continuation replayed")
	}
	var row struct {
		AttemptCount   int
		SourceAttempts string
		FailureHistory string
		Status         string
	}
	db.Raw("SELECT attempt_count,source_attempts::text,failure_history::text,status FROM lark_abee_group_todo_resource_retries").Scan(&row)
	if row.AttemptCount != 4 || !strings.Contains(row.SourceAttempts, "4") || !strings.Contains(row.FailureHistory, "_test_debug_repair") || !strings.Contains(row.FailureHistory, "_test_debug_continuation") || row.Status != "RESOLVED" {
		t.Fatalf("history or budget changed: %+v", row)
	}
	var count int
	db.Raw("SELECT inference_attempt_count FROM lark_abee_group_todo_runs WHERE id=?::uuid", partial).Scan(&count)
	if count != 1 {
		t.Fatal("operator changed model counter", count)
	}
}
