package logic

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type todoBudgetResourceLookup struct{ large []byte }

func (f todoBudgetResourceLookup) GetMessageResource(_ context.Context, _ string, a larkabee.LarkAttachment) (larkabee.UploadFile, error) {
	data := f.large
	if a.Key == "small" {
		data = []byte("small")
	}
	return larkabee.UploadFile{Name: "evidence.png", Data: data}, nil
}

func TestTodoRejectedResourceDoesNotConsumeIndependentSourceBudget(t *testing.T) {
	lookup := todoBudgetResourceLookup{large: make([]byte, maxAbeeDailyAttachmentBytes/2+1)}
	for _, tail := range []larkopenapi.ChatMessage{
		todoEvidenceMessage("om_tail", "我负责提交另一份记录"),
		todoResourceMessage("om_tail", "image", `{"image_key":"small"}`),
	} {
		t.Run(tail.MsgType, func(t *testing.T) {
			messages := []larkopenapi.ChatMessage{
				todoResourceMessage("om_first", "image", `{"image_key":"large1"}`),
				todoResourceMessage("om_rejected", "image", `{"image_key":"large2"}`), tail,
			}
			healthy, resources, failures := isolateAbeeTodoResources(context.Background(), lookup, messages, nil)
			if failures["om_rejected"] != "RESOURCE_BUDGET_EXCEEDED" || failures["om_tail"] != "" || len(healthy) != 2 {
				t.Fatalf("rejected pack poisoned independent source: healthy=%d failures=%v", len(healthy), failures)
			}
			for _, r := range resources {
				if r.SourceMessageID == "om_rejected" {
					t.Fatal("rejected bytes entered the retained evidence")
				}
			}
		})
	}
}

func TestTodoUnknownAssigneeIsHeldWithoutContractRepair(t *testing.T) {
	e := todoPlanEvidence(t, "请小李提交接口说明")
	for _, ref := range []string{`"小李"`, `null`, `""`} {
		t.Run(ref, func(t *testing.T) {
			x := &todoReviewSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请小李提交接口说明","action":"提交接口说明","decision":"defer","assignee_kind":"unresolved","assignee_ref":` + ref + `}]}`}}
			r := &todoReviewSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"defer","evidence_quote":"请小李提交接口说明","reason":"负责人无法唯一确定，暂不创建"}]}`}}
			out, err := RunAbeeTodoAgents(context.Background(), x, r, e)
			if err != nil || x.calls != 1 || r.calls != 1 || len(out.Accepted) != 0 || out.PendingSources["om_one"] != "AWAITING_CLARIFICATION" {
				t.Fatalf("normal business ambiguity became repeated inference: extract=%d review=%d result=%+v error=%v", x.calls, r.calls, out, err)
			}
		})
	}
}

func TestTodoClarificationHoldDoesNotOccupyTechnicalRetryLease(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := repo.NewAbeeTodoThreadRepository(db)
	start, end := todoEvidenceWindow()
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	if err := store.RecordResourceFailures(ctx, scope, map[string]string{"om_unknown": "AWAITING_CLARIFICATION"}); err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"})
	if err != nil || claim != nil {
		t.Fatalf("identity ambiguity consumed automatic retry: %+v %v", claim, err)
	}
	if err := store.RecordResourceFailures(ctx, scope, map[string]string{"om_network": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	claim, err = store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"})
	if err != nil || claim == nil || strings.Join(claim.SourceIDs(), ",") != "om_network" {
		t.Fatalf("technical claim included a held source: %+v %v", claim, err)
	}
	if err := store.FinishResourceRetry(ctx, *claim, nil, true); err != nil {
		t.Fatal(err)
	}
	var remaining struct{ FailedSources json.RawMessage }
	if err := db.Raw("SELECT failed_sources FROM lark_abee_group_todo_resource_retries WHERE id=?::uuid", claim.ID).Scan(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	var gaps map[string]string
	if json.Unmarshal(remaining.FailedSources, &gaps) != nil || len(gaps) != 1 || gaps["om_unknown"] != "AWAITING_CLARIFICATION" {
		t.Fatalf("held source was lost when technical retry completed: %s", remaining.FailedSources)
	}
}

func TestTodoRetryDoesNotReopenIndependentSourcesForInference(t *testing.T) {
	start, end := todoEvidenceWindow()
	messages := []larkopenapi.ChatMessage{
		todoEvidenceMessage("om_done", "我负责今天18:00前提交报告"),
		todoEvidenceMessage("om_retry", "请小李补齐接口说明"),
	}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: messages}}
	e, err := CollectAbeeTodoWindowEvidence(context.Background(), reader,
		abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}},
		AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3},
			WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute, ResourceFailures: &todoFailureRecorderFake{}, RetrySourceIDs: []string{"om_retry"}},
		func() time.Time { return end.Add(time.Minute) })
	if err != nil || len(e.Sources) != 1 || e.Sources[0].Handle != "om_retry" || len(e.ContextSources) != 1 || e.ContextSources[0].Handle != "om_done" {
		t.Fatalf("retry expanded its actionable scope: sources=%+v context=%+v error=%v", e.Sources, e.ContextSources, err)
	}
}

func TestTodoBusinessHoldFamilyDoesNotTurnIntoTechnicalRetry(t *testing.T) {
	for _, technical := range []bool{false, true} {
		t.Run(map[bool]string{false: "business-only", true: "unread-material"}[technical], func(t *testing.T) {
			e := AbeeTodoEvidence{Sources: []AbeeTodoEvidenceSource{{Handle: "root", ThreadID: "topic"}, {Handle: "reply", RootID: "root", ThreadID: "topic"}, {Handle: "independent"}}}
			x := AbeeTodoExtraction{Candidates: []AbeeTodoExtractCandidate{{CandidateHandle: "c", SourceHandle: "root", Decision: "defer"}}}
			r := AbeeTodoReview{Coverage: []AbeeTodoCoverage{{SourceHandle: "root", Status: "checked"}, {SourceHandle: "reply", Status: "checked"}, {SourceHandle: "independent", Status: "checked"}}, Verdicts: []AbeeTodoReviewVerdict{{CandidateHandle: "c", Decision: "defer"}}}
			if technical {
				r.Coverage[1].Status = "needs_recheck"
			}
			pending := abeeTodoReviewPendingSources(e, x, r)
			if pending["independent"] != "" {
				t.Fatalf("independent source blocked: %v", pending)
			}
			for _, id := range []string{"root", "reply"} {
				if technical {
					if pending[id] == "" || pending[id] == repo.AbeeTodoAwaitingClarification {
						t.Fatalf("unread material lost technical retry: %v", pending)
					}
				} else if pending[id] != repo.AbeeTodoAwaitingClarification {
					t.Fatalf("business hold became retry: %v", pending)
				}
			}
		})
	}
}
