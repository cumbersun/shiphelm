package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"
)

func feedbackText(s string) *string { return &s }
func feedbackBool(v bool) *bool     { return &v }
func TestFeedbackSuggestionSuspendFromUnsavedConclusion(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"有效建议","priority":"P1","reply":"原回复"}}`)
	if !strings.Contains(strings.Join(feedbackWorkflowActionCodes(row), ","), "suspend") {
		t.Fatal("the current PD must be allowed to suspend with a newly selected conclusion")
	}
	module, snapshot, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "suspend", Fields: FeedbackActionFields{
		NextFollowUpAt: feedbackText("2026-10-20T10:00:00+08:00"), SuspendReason: feedbackText("等待用户补充"), SuggestionEvaluation: &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText("无法判断"), Reply: feedbackText("请补充场景")},
	}})
	if err != nil || module != "" || len(snapshot) != 0 || !row.IsSuspended || row.Stage != "processing" || row.CurrentStep != "suggestion_evaluation" || row.NodeAttempt != 4 || row.CycleNo != 2 {
		t.Fatal("suspension changed the processing node or created a formal result", row, module, err)
	}
	var draft types.FeedbackSuggestionNodeData
	if json.Unmarshal(row.NodeData, &draft) != nil || feedbackConclusion(draft.SuggestionEvaluation.Conclusion) != "无法判断" || *draft.SuggestionEvaluation.Reply != "请补充场景" || draft.SuggestionEvaluation.Priority != nil {
		t.Fatal("suspension did not retain the current assessment and hidden draft", draft)
	}
	if got := feedbackWorkflowActionCodes(row); len(got) != 1 || got[0] != "resume" {
		t.Fatal("suspended node exposes submission", got)
	}
	if err := resumeFeedback(row); err != nil || row.IsSuspended || row.Stage != "processing" || row.CurrentStep != "suggestion_evaluation" || row.NodeAttempt != 4 || row.CycleNo != 2 {
		t.Fatal("resume advanced the processing node", row, err)
	}
	before, _ := json.Marshal(row)
	if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "suspend", Fields: FeedbackActionFields{NextFollowUpAt: feedbackText("2026-10-20T10:00:00+08:00"), SuspendReason: feedbackText("等待"), SuggestionEvaluation: &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText("无效建议")}}}); err == nil {
		t.Fatal("a conclusion other than indeterminate was suspended")
	}
	after, _ := json.Marshal(row)
	if string(before) != string(after) {
		t.Fatal("invalid suspension changed the ticket")
	}
}

func workflowRow(kind, stage, step string) *repo.FeedbackTicketRecord {
	return &repo.FeedbackTicketRecord{FeedbackType: kind, Stage: stage, CurrentStep: step, NodeData: repo.JSONBytes("{}"), NodeResultValidity: repo.JSONBytes("{}"), CycleNo: 2, NodeAttempt: 4}
}
func TestFeedbackWorkflowConfirmedConclusionBranches(t *testing.T) {
	for _, conclusion := range []string{"有效建议", "无效建议", "无法判断"} {
		row := workflowRow("suggestion", "processing", "suggestion_evaluation")
		fields := FeedbackActionFields{SuggestionEvaluation: &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText(conclusion), Reply: feedbackText("回复")}}
		if conclusion != "无效建议" && conclusion != "无法判断" {
			fields.SuggestionEvaluation.SuggestionType = feedbackText("交互优化")
			fields.SuggestionEvaluation.Priority = feedbackText("P1")
			fields.SuggestionEvaluation.Complexity = feedbackText("L3")
		}
		module, data, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_processing", Fields: fields})
		if err != nil || row.Stage != "pending_confirmation" || row.CurrentStep != "ts_confirmation" || module != "suggestionEvaluation" || len(data) == 0 {
			t.Fatalf("%s: %+v %s %s %v", conclusion, row, module, data, err)
		}
	}
	for _, conclusion := range []string{"确认 Bug", "非 Bug", "无法判断"} {
		row := workflowRow("issue", "processing", "issue_evaluation")
		module, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_issue_evaluation", Fields: FeedbackActionFields{IssueEvaluation: &types.FeedbackIssueEvaluation{EngineeringConclusion: feedbackText(conclusion), IssueType: feedbackText("交互优化问题"), Comment: feedbackText("说明")}}})
		expected := "pending_confirmation"
		if err != nil || row.Stage != expected || module != "issueEvaluation" {
			t.Fatalf("%s: %+v %v", conclusion, row, err)
		}
	}
}

func TestFeedbackWorkflowCloseRequiresConditionalDescriptions(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		row := workflowRow(kind, "pending_review", "ts_review")
		raw := json.RawMessage(`{"timeliness":"持续提升","accuracy":"检查通过","resolutionRate":"持续提升","timelinessDescription":"跟进及时性待改进","resolutionRateDescription":"继续跟进解决"}`)
		if kind == "issue" {
			raw = json.RawMessage(`{"timeliness":{"result":"持续提升","problemDescription":"需要跟进"},"analysis":{"result":"检查通过"},"accuracy":{"result":"持续提升","problemDescription":"补充准确回复"},"reasonableness":{"result":"检查通过"},"productSuggestion":"无"}`)
		}
		module, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "close", Fields: FeedbackActionFields{Review: raw}})
		if err != nil || module != "review" || row.Stage != "closed" || row.ClosedAt == nil || row.Resolution != nil {
			t.Fatalf("%s %+v %v", kind, row, err)
		}
		row = workflowRow(kind, "pending_review", "ts_review")
		if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "close", Fields: FeedbackActionFields{Review: json.RawMessage(`{}`)}}); err == nil || row.Stage != "pending_review" {
			t.Fatal("missing dimensions closed")
		}
		for _, invalid := range []string{"未知结果", "通过", "检查通过 "} {
			row = workflowRow(kind, "pending_review", "ts_review")
			bad := json.RawMessage(strings.Replace(string(raw), "持续提升", invalid, 1))
			if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "close", Fields: FeedbackActionFields{Review: bad}}); err == nil || row.Stage != "pending_review" {
				t.Fatal("invalid review option closed", kind, invalid)
			}
		}
	}
}

func TestFeedbackWorkflowSuspensionAndClosedPreserveData(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"无法判断","priority":"P1","reply":"保留"}}`)
	_, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "suspend", Fields: FeedbackActionFields{NextFollowUpAt: feedbackText("2026-10-20T10:00:00+08:00"), SuspendReason: feedbackText("等待补充")}})
	if err != nil || !row.IsSuspended || row.Stage != "processing" || row.NodeAttempt != 4 || row.CycleNo != 2 {
		t.Fatal(row, err)
	}
	if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_processing"}); err == nil {
		t.Fatal("paused node submitted")
	}
	row = workflowRow("issue", "closed", "closed")
	row.NodeResultValidity = repo.JSONBytes(`{"issueEvaluation":{"submissionId":"qc","valid":true},"issueProcessing":{"submissionId":"process","valid":true},"confirmation":{"submissionId":"ts","valid":true},"review":{"submissionId":"review","valid":true}}`)
	before, _ := json.Marshal(row)
	if _, _, err = applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "reopen"}); err == nil {
		t.Fatal("closed ticket reopened")
	}
	after, _ := json.Marshal(row)
	if string(before) != string(after) {
		t.Fatal("closed historical data changed")
	}
}

func TestFeedbackSuspendRejectsOtherTypeAndHiddenFields(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		row := workflowRow(kind, "processing", "suggestion_evaluation")
		if kind == "issue" {
			row.Stage, row.CurrentStep = "pending_confirmation", "ts_confirmation"
		}
		before, _ := json.Marshal(row)
		fields := FeedbackActionFields{NextFollowUpAt: feedbackText("2026-10-20T10:00:00+08:00"), SuspendReason: feedbackText("等待补充"), SuggestionEvaluation: &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText("无法判断"), Priority: feedbackText("P1")}}
		if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "suspend", Fields: fields}); err == nil {
			t.Fatalf("%s accepted an unrelated or hidden field", kind)
		}
		after, _ := json.Marshal(row)
		if string(before) != string(after) {
			t.Fatal("rejected action mutated the ticket")
		}
	}
}

func TestFeedbackWorkflowHiddenValuesClearedFromDraftAndSubmission(t *testing.T) {
	for _, conclusion := range []string{"无效建议", "无法判断"} {
		t.Run(conclusion, func(t *testing.T) {
			row := workflowRow("suggestion", "processing", "suggestion_evaluation")
			row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"有效建议","priority":"P1","suggestionType":"交互优化","complexity":"L3","reply":"旧回复"}}`)
			_, snapshot, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_processing", Fields: FeedbackActionFields{SuggestionEvaluation: &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText(conclusion), Reply: feedbackText("新回复")}}})
			var draft types.FeedbackSuggestionNodeData
			var formal types.FeedbackSuggestionEvaluation
			if err != nil || json.Unmarshal(row.NodeData, &draft) != nil || json.Unmarshal(snapshot, &formal) != nil {
				t.Fatal(err)
			}
			if draft.SuggestionEvaluation.Priority != nil || formal.Priority != nil || formal.SuggestionType != nil || formal.Complexity != nil || feedbackConclusion(formal.Conclusion) != conclusion || formal.Reply == nil || *formal.Reply != "新回复" {
				t.Fatalf("draft=%+v formal=%+v", draft, formal)
			}
		})
	}
}
