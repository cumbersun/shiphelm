package logic

import (
	"slices"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func TestREQ10237EvaluationCommentsAndInvalidReplyRequired(t *testing.T) {
	for _, conclusion := range []string{"非 Bug", "无法判断"} {
		row := &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "processing", CurrentStep: "issue_evaluation", NodeData: repo.JSONBytes(`{}`)}
		request := FeedbackActionRequest{Action: "submit_issue_evaluation", Fields: FeedbackActionFields{IssueEvaluation: &types.FeedbackIssueEvaluation{EngineeringConclusion: &conclusion}}}
		if _, _, err := applyFeedbackWorkflow(row, request); err == nil {
			t.Fatal("empty comment accepted", conclusion)
		}
		request.Fields.IssueEvaluation.Comment = feedbackText("<p><br></p>")
		if _, _, err := applyFeedbackWorkflow(row, request); err == nil {
			t.Fatal("blank HTML accepted", conclusion)
		}
		request.Fields.IssueEvaluation.Comment = feedbackText("产研说明")
		if _, _, err := applyFeedbackWorkflow(row, request); err != nil {
			t.Fatal(conclusion, err)
		}
	}
	row := &repo.FeedbackTicketRecord{FeedbackType: "suggestion", Stage: "processing", CurrentStep: "suggestion_evaluation", NodeData: repo.JSONBytes(`{}`)}
	if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_processing", Fields: FeedbackActionFields{SuggestionEvaluation: &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText("无效建议")}}}); err == nil {
		t.Fatal("invalid suggestion submitted without reply")
	}
}

func TestREQ10237SuspensionBelongsToPDQCNotTS(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		row := &repo.FeedbackTicketRecord{FeedbackType: kind, Stage: "processing", CurrentStep: "suggestion_evaluation", NodeData: repo.JSONBytes(`{}`)}
		fields := FeedbackActionFields{SuspendReason: feedbackText("延后处理"), NextFollowUpAt: feedbackText("2027-01-01T00:00:00Z")}
		if kind == "issue" {
			row.CurrentStep = "issue_evaluation"
			fields.IssueEvaluation = &types.FeedbackIssueEvaluation{EngineeringConclusion: feedbackText("无法判断"), Comment: feedbackText("等待补充")}
		} else {
			fields.SuggestionEvaluation = &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText("有效建议")}
		}
		if !slices.Contains(feedbackWorkflowActionCodes(row), "suspend") {
			t.Fatal("handler cannot suspend", kind)
		}
		if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "suspend", Fields: fields}); err != nil || !row.IsSuspended {
			t.Fatal(kind, err)
		}
		if !canResumeFeedback(row) {
			t.Fatal("processing suspension cannot resume", kind)
		}
	}
	row := &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "pending_confirmation", CurrentStep: "ts_confirmation", NodeData: repo.JSONBytes(`{}`)}
	if slices.Contains(feedbackWorkflowActionCodes(row), "suspend") {
		t.Fatal("TS must not have suspend action")
	}
	if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "suspend", Fields: FeedbackActionFields{SuspendReason: feedbackText("等待"), NextFollowUpAt: feedbackText("2027-01-01T00:00:00Z"), Confirmation: &types.FeedbackIssueConfirmation{Comment: feedbackText("等待")}}}); err == nil {
		t.Fatal("direct TS suspension accepted")
	}
	row.IsSuspended = true
	if !canResumeFeedback(row) {
		t.Fatal("legacy suspended TS task cannot recover")
	}
}
