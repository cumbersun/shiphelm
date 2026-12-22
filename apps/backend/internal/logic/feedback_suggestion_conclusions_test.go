package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestFeedbackSuggestionRemovedConclusionsRejected(t *testing.T) {
	for _, conclusion := range []string{"计划支持", "长期规划"} {
		t.Run(conclusion, func(t *testing.T) {
			row := workflowRow("suggestion", "processing", "suggestion_evaluation")
			before := string(row.NodeData)
			value := &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText(conclusion), SuggestionType: feedbackText("配置修改"), Priority: feedbackText("P1"), Complexity: feedbackText("L1"), Reply: feedbackText("说明")}
			if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_processing", Fields: FeedbackActionFields{SuggestionEvaluation: value}}); err == nil {
				t.Fatal("removed conclusion submitted")
			}
			raw, _ := json.Marshal(map[string]any{"suggestionEvaluation": value})
			if err := applyFeedbackDraft(row, FeedbackDraftRequest{NodeData: raw}); err == nil {
				t.Fatal("removed conclusion saved")
			}
			if string(row.NodeData) != before || row.Stage != "processing" {
				t.Fatal("invalid request changed data")
			}
		})
	}
}

func TestFeedbackSuggestionReplyRequiredForInvalidAndUnknown(t *testing.T) {
	for _, conclusion := range []string{"有效建议", "无效建议", "无法判断"} {
		for _, reply := range []*string{nil, feedbackText("<p><br></p>"), feedbackText("补充说明")} {
			row := workflowRow("suggestion", "processing", "suggestion_evaluation")
			value := &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText(conclusion), Reply: reply}
			if conclusion == "有效建议" {
				value.SuggestionType, value.Priority, value.Complexity = feedbackText("配置修改"), feedbackText("P1"), feedbackText("L1")
			}
			_, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_processing", Fields: FeedbackActionFields{SuggestionEvaluation: value}})
			wantError := (conclusion == "无法判断" || conclusion == "无效建议") && (reply == nil || *reply != "补充说明")
			if (err != nil) != wantError {
				t.Fatalf("%s reply=%v: %v", conclusion, reply, err)
			}
		}
	}
}
