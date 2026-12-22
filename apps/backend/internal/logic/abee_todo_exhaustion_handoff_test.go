package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTodoExhaustedFrozenRunHasDurableFailureInsteadOfSchedulerLoop(t *testing.T) {
	e := todoPlanEvidence(t, "我来整理检查点")
	e.isolationEnabled = true
	runs := &abeeTodoRunStoreFake{budgetDenied: true}
	items := &abeeTodoSubmitStoreFake{}
	failures := &todoFailureRecorderFake{}
	x := &abeeTodoAgentFake{}
	r := &abeeTodoAgentFake{}
	_, end := todoEvidenceWindow()
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: failures}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", "我来整理检查点")}}}
	out, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, reader, runs, items, x, r, e, input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || out.Disposition == "" || out.ResourceFailures["om_one"] != "INFERENCE_BUDGET_EXHAUSTED" || failures.failures["om_one"] != "INFERENCE_BUDGET_EXHAUSTED" || !runs.recorded || items.called || x.input.Prompt != "" || r.input.Prompt != "" {
		t.Fatalf("budget exhaustion has no durable exit: result=%+v failure=%v recorded=%v err=%v", out, failures.failures, runs.recorded, err)
	}
}

func TestTodoExhaustedSourceDoesNotConsumeNewIndependentRetry(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	store := repo.NewAbeeTodoThreadRepository(db)
	ctx := context.Background()
	start, end := todoEvidenceWindow()
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_old": "INFERENCE_BUDGET_EXHAUSTED", "om_new": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_old": "EXTRACT_INFERENCE_FAILED"}); err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"})
	if err != nil || claim == nil || strings.Join(claim.SourceIDs(), ",") != "om_new" {
		t.Fatalf("exhausted source was automatically replayed: %+v %v", claim, err)
	}
	if err = store.FinishResourceRetry(ctx, *claim, nil, true); err != nil {
		t.Fatal(err)
	}
	var row struct {
		FailedSources json.RawMessage
		LastErrorCode string
	}
	if err = db.Raw("SELECT failed_sources,last_error_code FROM lark_abee_group_todo_resource_retries WHERE id=?::uuid", claim.ID).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	var f map[string]string
	_ = json.Unmarshal(row.FailedSources, &f)
	if len(f) != 1 || f["om_old"] != "INFERENCE_BUDGET_EXHAUSTED" || row.LastErrorCode != "INFERENCE_BUDGET_EXHAUSTED" {
		t.Fatalf("technical terminal state hidden or lost: %+v %s", row, f)
	}
	again, err := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"})
	if err != nil || again != nil {
		t.Fatalf("terminal retry claimed again: %+v %v", again, err)
	}
}
