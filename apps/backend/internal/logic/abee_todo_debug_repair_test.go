package logic

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestTodoDebugRepairOnlyOncePreservesHistoryAndNormalWorker(t *testing.T) {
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
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}
	store := repo.NewAbeeTodoThreadRepository(db)
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_original": repo.AbeeTodoInferenceBudgetExhausted}); err != nil {
		t.Fatal(err)
	}
	var retryID string
	if err = db.Raw("SELECT id FROM lark_abee_group_todo_resource_retries").Scan(&retryID).Error; err != nil {
		t.Fatal(err)
	}
	runs := repo.NewAbeeTodoRunRepository(db)
	runID, err := runs.Freeze(ctx, repo.AbeeTodoRun{Environment: "test", AppID: scope.AppID, ChatID: scope.ChatID, MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: scope.WindowStart, WindowEnd: scope.WindowEnd, EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("UPDATE lark_abee_group_todo_runs SET inference_attempt_count=4,review_disposition='deferred',review_digest=?,reviewed_at=now() WHERE id=?::uuid", strings.Repeat("c", 64), runID).Error; err != nil {
		t.Fatal(err)
	}
	in := repo.AbeeTodoDebugRepair{Environment: "test", AppID: scope.AppID, ChatID: scope.ChatID, Campaign: "qc", RetryID: retryID, RunID: runID, Start: start.Add(-time.Hour), End: start.Add(3 * time.Hour), SourceIDs: []string{"om_original"}, Fix: strings.Repeat("d", 40)}
	for _, mode := range []string{"prod", "expired", "wrong-source", "wrong-campaign", "invalid-fix"} {
		next := in
		switch mode {
		case "prod":
			next.Environment = "prod"
		case "expired":
			next.End = start
		case "wrong-source":
			next.SourceIDs = []string{"om_unrelated"}
		case "wrong-campaign":
			next.Campaign = "other"
		case "invalid-fix":
			next.Fix = "guessed"
		}
		if ok, _ := store.GrantDebugRepair(ctx, next); ok {
			t.Fatalf("unsafe grant: %s", mode)
		}
	}
	if err = db.Exec(`INSERT INTO lark_abee_group_todos(environment,app_id,chat_id,source_message_id,source_item_key,source_version,membership_generation,run_kind,debug_run_id,summary,assignee_open_id,due_date,recognized_at,create_after,status)
 VALUES('test','abee-dev','oc_group','om_original','one','v1',3,'debug','qc','existing intent','ou_owner',current_date,now(),now(),'CREATE_UNKNOWN')`).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := store.GrantDebugRepair(ctx, in); err != nil || ok {
		t.Fatalf("UNKNOWN intent allowed repair: %v %v", ok, err)
	}
	if err = db.Exec("DELETE FROM lark_abee_group_todos").Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ch := make(chan bool, 4)
	for n := 0; n < 4; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, e := store.GrantDebugRepair(ctx, in)
			if e != nil {
				t.Error(e)
			}
			ch <- ok
		}()
	}
	wg.Wait()
	close(ch)
	wins := 0
	for ok := range ch {
		if ok {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("expected one explicit grant, got %d", wins)
	}
	var count int
	if err = db.Raw("SELECT inference_attempt_count FROM lark_abee_group_todo_runs WHERE id=?::uuid", runID).Scan(&count).Error; err != nil || count != 4 {
		t.Fatalf("original history reset: %d %v", count, err)
	}
	var history string
	if err = db.Raw("SELECT failure_history::text FROM lark_abee_group_todo_resource_retries WHERE id=?::uuid", retryID).Scan(&history).Error; err != nil || !strings.Contains(history, repo.AbeeTodoInferenceBudgetExhausted) {
		t.Fatalf("failure lost: %s %v", history, err)
	}
	claim, err := store.ClaimResourceRetry(ctx, "test", scope.AppID, "debug", "qc", []string{scope.ChatID})
	if err != nil || claim == nil || claim.AttemptCount != 1 {
		t.Fatalf("normal worker cannot recover: %+v %v", claim, err)
	}
	if err = store.FinishResourceRetry(ctx, *claim, nil, true); err != nil {
		t.Fatal(err)
	}
	if ok, _ := store.GrantDebugRepair(ctx, in); ok {
		t.Fatal("finished repair granted twice")
	}
}
