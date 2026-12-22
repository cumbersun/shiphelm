package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTodoDebugPendingRecheckFencesEveryOriginalIntent(t *testing.T) {
	for _, mode := range []string{"allowed", "missing_id", "wrong_version", "creating", "unknown", "remote", "cancelled", "active"} {
		t.Run(mode, func(t *testing.T) {
			db := tasklistPipelineDB(t)
			for _, name := range []string{"add_lark_abee_group_todo_resource_retries.sql", "add_lark_abee_group_todo_edits.sql", "add_lark_abee_group_todo_supplements.sql"} {
				b, e := os.ReadFile("../../sql/migrations/" + name)
				if e != nil || db.Exec(string(b)).Error != nil {
					t.Fatal("fixture")
				}
			}
			ctx := context.Background()
			start := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
			end := start.Add(10 * time.Minute)
			proof, _ := json.Marshal(map[string]any{"chat_id": "oc_group", "membership_generation": 3, "window_start": start.Format(time.RFC3339), "window_end": end.Format(time.RFC3339), "sources": []map[string]string{{"source_handle": "om_original", "source_version": "v1"}, {"source_handle": "om_gap", "source_version": "v1"}}})
			h := sha256.Sum256(proof)
			scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "pending-recheck", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: start, WindowEnd: end}
			store := repo.NewAbeeTodoThreadRepository(db)
			if e := store.RecordResourceFailures(ctx, scope, map[string]string{"om_original": "PRECHECK_EVIDENCE_CHANGED"}); e != nil {
				t.Fatal(e)
			}
			var retry string
			db.Raw("SELECT id FROM lark_abee_group_todo_resource_retries").Scan(&retry)
			run, e := repo.NewAbeeTodoRunRepository(db).Freeze(ctx, repo.AbeeTodoRun{Environment: scope.Environment, AppID: scope.AppID, ChatID: scope.ChatID, MembershipGeneration: 3, RunKind: scope.RunKind, DebugRunID: scope.DebugRunID, WindowStart: start, WindowEnd: end, EvidenceDigest: hex.EncodeToString(h[:]), ContractDigest: strings.Repeat("b", 64)})
			if e != nil {
				t.Fatal(e)
			}
			now := time.Now().UTC()
			item := repo.AbeeTodoItem{Environment: scope.Environment, AppID: scope.AppID, ChatID: scope.ChatID, MembershipGeneration: 3, RunKind: scope.RunKind, DebugRunID: scope.DebugRunID, SourceMessageID: "om_original", SourceVersion: "v1", Summary: "整理原核对表", AssigneeOpenID: "ou_owner", DueDate: now.Add(24 * time.Hour).Format(time.DateOnly), RecognizedAt: now, CreateAfter: now.Add(10 * time.Minute)}
			saved, e := repo.NewAbeeTodoRepository(db).SubmitReviewedRun(ctx, run, scope.Environment, scope.AppID, hex.EncodeToString(h[:]), strings.Repeat("c", 64), []repo.AbeeTodoSubmission{{CandidateHandle: "c1", EvidenceQuote: "我整理原核对表", Item: item}})
			if e != nil || len(saved) != 1 {
				t.Fatal(e)
			}
			db.Exec("UPDATE lark_abee_group_todos SET status='PRECHECK_BLOCKED',last_error_code='REVIEW_REFRESH_REQUIRED'")
			db.Exec(`UPDATE lark_abee_group_todo_resource_retries SET attempt_count=4,source_attempts='{"om_original":4}',last_error_code='RETRY_BUDGET_EXHAUSTED'`)
			ids := []string{saved[0].ID}
			switch mode {
			case "missing_id":
				ids = nil
			case "wrong_version":
				db.Exec("UPDATE lark_abee_group_todos SET source_version='v2'")
			case "creating":
				checkedExec(t, db, "UPDATE lark_abee_group_todos SET status='CREATING',locked_until=now()+interval '1 minute'")
			case "unknown":
				db.Exec("UPDATE lark_abee_group_todos SET status='CREATE_UNKNOWN'")
			case "remote":
				checkedExec(t, db, "UPDATE lark_abee_group_todos SET status='CREATED',task_guid='00000000-0000-4000-8000-000000000001'")
			case "cancelled":
				db.Exec("UPDATE lark_abee_group_todos SET cancelled_at=now()")
			case "active":
				checkedExec(t, db, "UPDATE lark_abee_group_todo_resource_retries SET locked_until=now()+interval '1 minute'")
			}
			in := repo.AbeeTodoDebugRecheck{Environment: scope.Environment, AppID: scope.AppID, ChatID: scope.ChatID, Campaign: scope.DebugRunID, RetryID: retry, RunID: run, Fix: strings.Repeat("d", 40), Start: start.Add(-time.Hour), End: now.Add(time.Hour), EvidenceJSON: proof, SourceIDs: []string{"om_original", "om_gap"}, PendingItemIDs: ids}
			ok, e := store.GrantDebugRecheck(ctx, in)
			if e != nil {
				t.Fatal(e)
			}
			if ok != (mode == "allowed") {
				t.Fatalf("mode=%s granted=%v", mode, ok)
			}
			var count int
			db.Raw("SELECT attempt_count FROM lark_abee_group_todo_resource_retries").Scan(&count)
			if count != 4 {
				t.Fatal("counter changed")
			}
			var after repo.AbeeTodoItem
			db.Raw("SELECT * FROM lark_abee_group_todos WHERE id=?::uuid", saved[0].ID).Scan(&after)
			if after.ID != saved[0].ID || after.CreateToken != saved[0].CreateToken || after.CreateAfter != saved[0].CreateAfter {
				t.Fatal("existing intent changed")
			}
			if ok {
				again, e := store.GrantDebugRecheck(ctx, in)
				if e != nil || again {
					t.Fatal("second grant refunded budget")
				}
			}
		})
	}
}

func checkedExec(t *testing.T, db *gorm.DB, query string) {
	t.Helper()
	if e := db.Exec(query).Error; e != nil {
		t.Fatal(e)
	}
}
