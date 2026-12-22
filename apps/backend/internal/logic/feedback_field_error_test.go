package logic

import (
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestFeedbackWorkflowReturnsFieldPathsWithoutMutatingNode(t *testing.T) {
	conclusion, reply := "无法判断", ""
	for _, tc := range []struct {
		kind, step, action, path string
		fields                   FeedbackActionFields
	}{
		{"suggestion", "suggestion_evaluation", "submit_processing", "suggestionEvaluation.reply", FeedbackActionFields{SuggestionEvaluation: &types.FeedbackSuggestionEvaluation{Conclusion: &conclusion, Reply: &reply}}},
		{"issue", "issue_evaluation", "submit_issue_evaluation", "issueEvaluation.comment", FeedbackActionFields{IssueEvaluation: &types.FeedbackIssueEvaluation{EngineeringConclusion: &conclusion, Comment: &reply}}},
	} {
		row := &repo.FeedbackTicketRecord{FeedbackType: tc.kind, Stage: "processing", CurrentStep: tc.step, NodeData: repo.JSONBytes(`{}`)}
		_, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: tc.action, Fields: tc.fields})
		var validation *FeedbackFieldValidationError
		if !errors.As(err, &validation) || validation.Fields[tc.path] == "" || !errors.Is(err, ErrFeedbackActionRequest) {
			t.Fatalf("field error for %s: %#v", tc.path, err)
		}
		if row.Stage != "processing" || string(row.NodeData) != `{}` {
			t.Fatal("invalid submission mutated node")
		}
	}
}
