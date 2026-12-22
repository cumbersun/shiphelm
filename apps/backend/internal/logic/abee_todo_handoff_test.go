package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoAssignedHandoffCreatesBothOwners(t *testing.T) {
	testAbeeTodoAssignedHandoff(t, false)
}
func TestAbeeTodoAssignedHandoffIncludesAuthorCommitment(t *testing.T) {
	testAbeeTodoAssignedHandoff(t, true)
}
func testAbeeTodoAssignedHandoff(t *testing.T, authorOwner bool) {
	text := "@_user_1 定义删除逻辑，完成后辛苦@_user_2 处理"
	if authorOwner {
		text = "@_user_1 定义删除逻辑，完成后我处理"
	}
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_one", text)
	m.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_sally","name":"Sally"}`), json.RawMessage(`{"key":"@_user_2","id":"ou_jory","name":"Jory"}`)}
	if authorOwner {
		m.Mentions = m.Mentions[:1]
		m.Sender.ID = "ou_jory"
	}
	ev, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	proposal := map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_one", "status": "candidate"}}, "candidates": []map[string]string{
		{"candidate_handle": "first", "source_handle": "om_one", "evidence_quote": text, "action": "定义删除逻辑", "decision": "create", "assignee_kind": "mention", "assignee_ref": "@_user_1", "dependency_quote": text},
		{"candidate_handle": "second", "source_handle": "om_one", "evidence_quote": text, "action": "待删除逻辑定义完成后处理", "decision": "create", "assignee_kind": "mention", "assignee_ref": "@_user_2", "dependency_quote": text},
	}}
	if authorOwner {
		row := proposal["candidates"].([]map[string]string)[1]
		row["assignee_kind"] = "absent"
		delete(row, "assignee_ref")
	}
	raw, _ := json.Marshal(proposal)
	ex, err := ValidateAbeeTodoExtraction(ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	verdict := map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_one", "status": "checked"}}, "verdicts": []map[string]string{
		{"candidate_handle": "first", "decision": "accept", "evidence_quote": text, "reason": "两人均已委派，先建待办保留顺序", "dependency_quote": text},
		{"candidate_handle": "second", "decision": "accept", "evidence_quote": text, "reason": "下游已明确派给Jory，执行等待上游", "dependency_quote": text},
	}}
	raw, _ = json.Marshal(verdict)
	rv, err := ValidateAbeeTodoReview(ev, ex, raw)
	if err != nil {
		t.Fatal(err)
	}
	rv.ResultDigest = strings.Repeat("a", 64)
	rv.RecognizedAt = end.Add(time.Minute)
	plan, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 2 {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	if plan[0].Item.AssigneeOpenID != "ou_sally" || plan[1].Item.AssigneeOpenID != "ou_jory" || !strings.Contains(plan[1].Item.Description, "工作衔接") || strings.Contains(plan[1].Item.Description, "@_user_") {
		t.Fatalf("handoff lost %+v", plan)
	}
	t.Run("each action may quote its own clause within the full handoff", func(t *testing.T) {
		partial := rv
		partial.Accepted = append([]AbeeTodoExtractCandidate(nil), rv.Accepted...)
		partial.Accepted[0].EvidenceQuote = "@_user_1 定义删除逻辑"
		partial.Accepted[1].EvidenceQuote = "辛苦@_user_2 处理"
		if authorOwner {
			partial.Accepted[1].EvidenceQuote = "我处理"
		}
		if got, err := PlanAbeeTodoReviewedRun(ev, partial, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err != nil || len(got) != 2 {
			t.Fatalf("grounded per-action quotes blocked assigned handoff: count=%d err=%v", len(got), err)
		}
	})

	t.Run("unrelated deferred candidate cannot split the approved handoff", func(t *testing.T) {
		semicolon := strings.Replace(text, "，", "；", 1)
		copyE := ev
		copyE.Sources = append([]AbeeTodoEvidenceSource(nil), ev.Sources...)
		copyE.Sources[0].ContentJSON = strings.Replace(ev.Sources[0].ContentJSON, text, semicolon, 1)
		copyE.parts = map[string][]string{"om_one": {semicolon}}
		copyR := rv
		copyR.Accepted = append([]AbeeTodoExtractCandidate(nil), rv.Accepted...)
		for i := range copyR.Accepted {
			copyR.Accepted[i].EvidenceQuote = semicolon
			copyR.Accepted[i].DependencyQuote = semicolon
		}
		copyR.DeferredCandidates = []AbeeTodoExtractCandidate{{SourceHandle: "om_other", EvidenceQuote: "负责人待确认"}}
		if got, err := PlanAbeeTodoReviewedRun(copyE, copyR, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err != nil || len(got) != 2 {
			t.Fatalf("unrelated hold broke the approved handoff: count=%d err=%v", len(got), err)
		}
	})

	for _, change := range []func(*AbeeTodoReview){
		func(r *AbeeTodoReview) { r.Accepted[1].reviewedDependency = false },
		func(r *AbeeTodoReview) { r.Accepted[1].ConditionText = "如果审批通过" },
		func(r *AbeeTodoReview) { r.Accepted[1].DependencyQuote = "如果审批通过" },
	} {
		copyR := rv
		copyR.Accepted = append([]AbeeTodoExtractCandidate(nil), rv.Accepted...)
		change(&copyR)
		if _, err := PlanAbeeTodoReviewedRun(ev, copyR, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
			t.Fatal("unreviewed/contingent dependency bypassed gate")
		}
	}
	rv.Accepted = rv.Accepted[1:]
	if _, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
		t.Fatal("unwitnessed upstream accepted")
	}
}
