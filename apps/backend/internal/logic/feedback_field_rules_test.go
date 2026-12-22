package logic

import (
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestFeedbackRequiredFieldsFollowTypeAndConclusion(t *testing.T) {
	for _, conclusion := range []string{"无效建议", "无法判断"} {
		row := workflowRow("suggestion", "processing", "suggestion_evaluation")
		row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"` + conclusion + `","priority":"旧值"}}`)
		fields, err := feedbackActionRequiredFields(row, "submit_processing")
		expected := []string{"suggestionEvaluation.conclusion"}
		if conclusion == "无法判断" || conclusion == "无效建议" {
			expected = append(expected, "suggestionEvaluation.reply")
		}
		if err != nil || !reflect.DeepEqual(fields, expected) {
			t.Fatal(fields, err)
		}
	}
	row := workflowRow("issue", "processing", "issue_evaluation")
	row.NodeData = repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"非 Bug"},"issueProcessing":{"hasFinancialLoss":true,"needsRetrospective":true}}`)
	fields, err := feedbackActionRequiredFields(row, "submit_issue_evaluation")
	if err != nil || !reflect.DeepEqual(fields, []string{"issueEvaluation.engineeringConclusion", "issueEvaluation.comment"}) {
		t.Fatal(fields, err)
	}
	for _, kind := range []string{"suggestion", "issue"} {
		row := workflowRow(kind, "pending_review", "ts_review")
		fields, err := feedbackActionRequiredFields(row, "close")
		expected := 3
		if kind == "issue" {
			expected = 5
		}
		if err != nil || len(fields) != expected {
			t.Fatal(fields, err)
		}
		for _, field := range fields {
			if field == "review.timeliness.problemDescription" {
				t.Fatal("extra closing gate", fields)
			}
		}
	}
}

func TestFeedbackSuspendMetadataIncludesConclusionGate(t *testing.T) {
	for _, tc := range []struct {
		conclusion string
		needsReply bool
	}{
		{conclusion: "有效建议"},
		{conclusion: "无法判断", needsReply: true},
		{conclusion: ""},
	} {
		t.Run(tc.conclusion, func(t *testing.T) {
			row := workflowRow("suggestion", "processing", "suggestion_evaluation")
			if tc.conclusion != "" {
				row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"` + tc.conclusion + `"}}`)
			}
			fields, err := feedbackActionRequiredFields(row, "suspend")
			expected := []string{"suspendReason", "nextFollowUpAt", "suggestionEvaluation.conclusion"}
			if tc.needsReply {
				expected = append(expected, "suggestionEvaluation.reply")
			}
			if err != nil || !reflect.DeepEqual(fields, expected) {
				t.Fatalf("suspend metadata: got %v (%v), want %v", fields, err, expected)
			}
		})
	}
}

func TestFeedbackSuspendMetadataPublishesNativeConclusionValue(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	values := feedbackActionAllowedFieldValues(row, "suspend")
	if !reflect.DeepEqual(values["suggestionEvaluation.conclusion"], []string{"有效建议", "无法判断"}) {
		t.Fatalf("suspend must expose both supported conclusions: %v", values)
	}
	if feedbackActionAllowedFieldValues(row, "submit_processing") != nil {
		t.Fatal("suspend-only gate leaked into submit")
	}
}
