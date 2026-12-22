package logic

import (
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestFeedbackAcceptChoosesTypeSpecificEvaluation(t *testing.T) {
	for kind, step := range map[string]string{"suggestion": "suggestion_evaluation", "issue": "issue_evaluation"} {
		t.Run(kind, func(t *testing.T) {
			row := &repo.FeedbackTicketRecord{FeedbackType: kind, Stage: "pending_acceptance", CurrentStep: "acceptance", NodeAttempt: 1, CycleNo: 1, Version: 1, NodeData: repo.JSONBytes(`{"confirmation":{"comment":"保留"}}`), NodeResultValidity: repo.JSONBytes(`{}`)}
			if err := acceptFeedback(row); err != nil {
				t.Fatal(err)
			}
			if row.Stage != "processing" || row.CurrentStep != step || row.NodeAttempt != 2 || row.CycleNo != 1 || row.Version != 1 || string(row.NodeData) != `{"confirmation":{"comment":"保留"}}` || string(row.NodeResultValidity) != `{}` {
				t.Fatalf("row=%+v", row)
			}
		})
	}
}

func TestFeedbackResumePreservesNodeAndSubmittedResults(t *testing.T) {
	reason := "等待补充"
	for _, row := range []*repo.FeedbackTicketRecord{
		{FeedbackType: "suggestion", Stage: "processing", CurrentStep: "suggestion_evaluation"},
		{FeedbackType: "issue", Stage: "pending_confirmation", CurrentStep: "ts_confirmation"},
	} {
		row.IsSuspended, row.SuspendReason, row.NodeAttempt, row.CycleNo, row.Version = true, &reason, 8, 2, 12
		row.NodeData, row.NodeResultValidity = repo.JSONBytes(`{"saved":"草稿"}`), repo.JSONBytes(`{"saved":"提交结果"}`)
		stage, step := row.Stage, row.CurrentStep
		if err := resumeFeedback(row); err != nil {
			t.Fatal(err)
		}
		if row.IsSuspended || row.SuspendReason != nil || row.Stage != stage || row.CurrentStep != step || row.NodeAttempt != 8 || row.CycleNo != 2 || row.Version != 12 || string(row.NodeData) != `{"saved":"草稿"}` || string(row.NodeResultValidity) != `{"saved":"提交结果"}` {
			t.Fatalf("row=%+v", row)
		}
	}
}

func TestFeedbackStageActionsRejectInvalidNodesWithoutMutation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		row   *repo.FeedbackTicketRecord
		apply func(*repo.FeedbackTicketRecord) error
	}{
		{"accept nil", nil, acceptFeedback},
		{"accept unknown type", &repo.FeedbackTicketRecord{FeedbackType: "other", Stage: "pending_acceptance", CurrentStep: "acceptance"}, acceptFeedback},
		{"accept already processing", &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "processing", CurrentStep: "issue_evaluation"}, acceptFeedback},
		{"accept wrong step", &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "pending_acceptance", CurrentStep: "ts_confirmation"}, acceptFeedback},
		{"accept suspended", &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "pending_acceptance", CurrentStep: "acceptance", IsSuspended: true}, acceptFeedback},
		{"resume nil", nil, resumeFeedback},
		{"resume active", &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "pending_confirmation", CurrentStep: "ts_confirmation"}, resumeFeedback},
		{"resume issue review stage", &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "pending_review", CurrentStep: "ts_review", IsSuspended: true}, resumeFeedback},
		{"resume wrong suggestion stage", &repo.FeedbackTicketRecord{FeedbackType: "suggestion", Stage: "pending_confirmation", CurrentStep: "ts_confirmation", IsSuspended: true}, resumeFeedback},
		{"resume closed", &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "closed", CurrentStep: "closed", IsSuspended: true}, resumeFeedback},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var before repo.FeedbackTicketRecord
			if tc.row != nil {
				before = *tc.row
			}
			if err := tc.apply(tc.row); !errors.Is(err, ErrFeedbackInvalidAction) {
				t.Fatal(err)
			}
			if tc.row != nil && (tc.row.Stage != before.Stage || tc.row.CurrentStep != before.CurrentStep || tc.row.IsSuspended != before.IsSuspended || tc.row.NodeAttempt != before.NodeAttempt) {
				t.Fatal("invalid action mutated ticket")
			}
		})
	}
}
