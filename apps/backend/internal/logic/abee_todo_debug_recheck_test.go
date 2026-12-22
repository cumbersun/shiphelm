package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTodoDebugFixedSourceCyclePreservesCountsAndCannotBeRefunded(t *testing.T) {
	db := tasklistPipelineDB(t)
	for _, name := range []string{"add_lark_abee_group_todo_resource_retries.sql", "add_lark_abee_group_todo_edits.sql", "add_lark_abee_group_todo_supplements.sql"} {
		b, err := os.ReadFile("../../sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Exec(string(b)).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	start := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	end := start.Add(10 * time.Minute)
	proof, _ := json.Marshal(map[string]any{"chat_id": "oc_group", "membership_generation": 3, "window_start": start.Format(time.RFC3339), "window_end": end.Format(time.RFC3339), "sources": []map[string]string{{"source_handle": "om_old"}, {"source_handle": "om_gap"}}})
	hash := sha256.Sum256(proof)
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	store := repo.NewAbeeTodoThreadRepository(db)
	if err := store.RecordResourceFailures(ctx, scope, map[string]string{"om_old": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	var retry string
	db.Raw("SELECT id FROM lark_abee_group_todo_resource_retries").Scan(&retry)
	runs := repo.NewAbeeTodoRunRepository(db)
	run, err := runs.Freeze(ctx, repo.AbeeTodoRun{Environment: "test", AppID: scope.AppID, ChatID: scope.ChatID, MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end, EvidenceDigest: hex.EncodeToString(hash[:]), ContractDigest: strings.Repeat("b", 64)})
	if err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE lark_abee_group_todo_runs SET review_disposition='ready',review_digest=?,reviewed_at=now(),submitted_at=now() WHERE id=?::uuid", strings.Repeat("c", 64), run)
	db.Exec(`UPDATE lark_abee_group_todo_resource_retries SET attempt_count=4,source_attempts='{"om_old":4}',last_error_code='RETRY_BUDGET_EXHAUSTED'`)
	in := repo.AbeeTodoDebugRecheck{Environment: "test", AppID: scope.AppID, ChatID: scope.ChatID, Campaign: "qc", RetryID: retry, RunID: run, Fix: strings.Repeat("d", 40), Start: start.Add(-time.Hour), End: start.Add(3 * time.Hour), EvidenceJSON: proof, SourceIDs: []string{"om_old", "om_gap"}}
	for _, mode := range []string{"prod", "expired", "proof", "outside", "legacy", "active", "known_resolved_gap", "supplement_unknown", "legacy_supplement_unknown", "unknown"} {
		v := in
		switch mode {
		case "prod":
			v.Environment = "prod"
		case "expired":
			v.End = start
		case "proof":
			v.EvidenceJSON = append(append([]byte(nil), proof...), byte(' '))
		case "outside":
			v.SourceIDs = []string{"om_other"}
		case "legacy":
			db.Exec(`UPDATE lark_abee_group_todo_resource_retries SET failure_history=failure_history||'{"_test_debug_continuation":{"state":"claimed"}}'`)
		case "active":
			db.Exec("UPDATE lark_abee_group_todo_resource_retries SET locked_until=now()+interval '2 minutes'")
		case "known_resolved_gap":
			db.Exec(`UPDATE lark_abee_group_todo_resource_retries SET source_attempts=source_attempts||'{"om_gap":3}'`)
		case "supplement_unknown", "legacy_supplement_unknown":
			if err := db.Exec(`INSERT INTO lark_abee_group_todos(id,environment,app_id,chat_id,source_message_id,source_item_key,source_version,membership_generation,run_kind,debug_run_id,summary,assignee_open_id,due_date,recognized_at,create_after,status,task_guid)VALUES('00000000-0000-0000-0000-000000000001','test','abee-dev','oc_group','om_target','target','v1',3,'debug','qc','original','ou_owner',current_date,now(),now(),'CREATED','00000000-0000-0000-0000-000000000002')`).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`INSERT INTO lark_abee_group_todo_edits(item_id,run_id,environment,app_id,chat_id,source_message_id,source_version,membership_generation,evidence_digest,review_digest,before_value,after_value,status,item_revision,source_check_revision,mutation_kind,supplement_parameters)VALUES('00000000-0000-0000-0000-000000000001',?::uuid,'test','abee-dev','oc_group','om_target','v1',3,?,?, '{}','{}','PATCH_UNKNOWN',1,1,'supplement','{"SourceMessageID":"om_gap"}')`, run, strings.Repeat("b", 64), strings.Repeat("c", 64)).Error; err != nil {
				t.Fatal(err)
			}
			if mode == "legacy_supplement_unknown" {
				db.Exec("UPDATE lark_abee_group_todo_edits SET supplement_parameters=NULL")
			}
		case "unknown":
			db.Exec(`INSERT INTO lark_abee_group_todos(environment,app_id,chat_id,source_message_id,source_item_key,source_version,membership_generation,run_kind,debug_run_id,summary,assignee_open_id,due_date,recognized_at,create_after,status)VALUES('test','abee-dev','oc_group','om_gap','one','v1',3,'debug','qc','unknown','ou_owner',current_date,now(),now(),'CREATE_UNKNOWN')`)
		}
		if ok, _ := store.GrantDebugRecheck(ctx, v); ok {
			t.Fatalf("unsafe recheck %s", mode)
		}
		db.Exec("UPDATE lark_abee_group_todo_resource_retries SET locked_until=NULL,failure_history=failure_history-'_test_debug_continuation'")
		db.Exec("DELETE FROM lark_abee_group_todo_edits")
		db.Exec("DELETE FROM lark_abee_group_todos")
		if mode == "known_resolved_gap" {
			db.Exec("UPDATE lark_abee_group_todo_resource_retries SET source_attempts=source_attempts-'om_gap'")
		}
	}
	if ok, err := store.GrantDebugRecheck(ctx, in); err != nil || !ok {
		t.Fatalf("cannot register exact bounded fix: %v %v", ok, err)
	}
	var count int
	db.Raw("SELECT attempt_count FROM lark_abee_group_todo_resource_retries").Scan(&count)
	if count != 4 {
		t.Fatal("registration changed count")
	}
	claims := 0
	for n := 0; n < 5; n++ {
		c, err := store.ClaimResourceRetry(ctx, "test", scope.AppID, "debug", "qc", []string{scope.ChatID})
		if err != nil {
			t.Fatal(err)
		}
		if c == nil {
			break
		}
		claims++
		if claims == 1 && len(c.SourceIDs()) != 2 {
			t.Fatalf("fixed exhausted source omitted from finite recovery: %v", c.SourceIDs())
		}
		failed := map[string]string{}
		json.Unmarshal(c.FailedSources, &failed)
		if err = store.FinishResourceRetry(ctx, *c, failed, true); err != nil {
			t.Fatal(err)
		}
		db.Exec("UPDATE lark_abee_group_todo_resource_retries SET next_retry_at=now()")
	}
	if claims != 4 {
		t.Fatalf("expected finite two old-source and four first-time-gap claims, got %d", claims)
	}
	var attempts string
	db.Raw("SELECT source_attempts::text FROM lark_abee_group_todo_resource_retries").Scan(&attempts)
	var counters map[string]int
	json.Unmarshal([]byte(attempts), &counters)
	if counters["om_old"] != 6 || counters["om_gap"] != 4 {
		t.Fatalf("counters reset or unbounded: %v", counters)
	}
	if ok, _ := store.GrantDebugRecheck(ctx, in); ok {
		t.Fatal("second grant refunded budget")
	}
}
