package logic

import (
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestFeedbackDraftIsCurrentModuleOnlyAndDoesNotSubmit(t *testing.T) {
	row := workflowRow("issue", "processing", "issue_processing")
	row.NodeData = repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"确认 Bug","comment":"保留 QC"},"issueProcessing":{"rootCause":"旧根因"}}`)
	beforeValidity := string(row.NodeResultValidity)
	if err := applyFeedbackDraft(row, FeedbackDraftRequest{NodeData: json.RawMessage(`{"issueEvaluation":{"comment":"新 QC 反馈"}}`)}); err != nil {
		t.Fatal(err)
	}
	if row.Stage != "processing" || row.CurrentStep != "issue_processing" || row.NodeAttempt != 4 || row.CycleNo != 2 || string(row.NodeResultValidity) != beforeValidity {
		t.Fatal("draft changed workflow or formal pointers", row)
	}
	var data map[string]map[string]any
	json.Unmarshal(row.NodeData, &data)
	if data["issueEvaluation"]["comment"] != "新 QC 反馈" || data["issueProcessing"]["rootCause"] != "旧根因" {
		t.Fatal(data)
	}
	for _, bad := range []string{`{"issueProcessing":{"rootCause":"覆盖历史根因"}}`, `{"suggestionEvaluation":{"reply":"wrong type"}}`, `{"issueProcessing":{"unknown":1}}`, `{"issueProcessing":null}`, `{}`} {
		before, _ := json.Marshal(row)
		if err := applyFeedbackDraft(row, FeedbackDraftRequest{NodeData: json.RawMessage(bad)}); err == nil {
			t.Fatalf("accepted %s", bad)
		}
		after, _ := json.Marshal(row)
		if string(before) != string(after) {
			t.Fatal("invalid draft mutated row")
		}
	}
}

func TestFeedbackSuspendedDraftRejectsBasicFields(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	row.IsSuspended = true
	if err := applyFeedbackDraft(row, FeedbackDraftRequest{Title: feedbackText("更新名称")}); err == nil || row.Title == "更新名称" || !row.IsSuspended {
		t.Fatal(row, err)
	}
	if err := applyFeedbackDraft(row, FeedbackDraftRequest{NodeData: json.RawMessage(`{"suggestionEvaluation":{"reply":"覆盖"}}`)}); err == nil {
		t.Fatal("suspended node draft changed")
	}
}

func TestFeedbackDraftChangingConclusionClearsHiddenStoredValues(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"priority":"P1","complexity":"L3","suggestionType":"交互优化"}}`)
	if err := applyFeedbackDraft(row, FeedbackDraftRequest{NodeData: json.RawMessage(`{"suggestionEvaluation":{"conclusion":"无法判断","reply":"等待信息"}}`)}); err != nil {
		t.Fatal(err)
	}
	var data map[string]map[string]any
	json.Unmarshal(row.NodeData, &data)
	if data["suggestionEvaluation"]["priority"] != nil {
		t.Fatal(data)
	}
}

func TestFeedbackDraftHiddenSuggestionValuesStayClearedAfterReselecting(t *testing.T) {
	for _, conclusion := range []string{"无效建议", "无法判断"} {
		t.Run(conclusion, func(t *testing.T) {
			row := workflowRow("suggestion", "processing", "suggestion_evaluation")
			beforeValidity := string(row.NodeResultValidity)
			payload, _ := json.Marshal(map[string]any{"suggestionEvaluation": map[string]string{
				"conclusion": conclusion, "reply": "回复", "suggestionType": "交互优化", "priority": "P2", "complexity": "L3",
			}})
			if err := applyFeedbackDraft(row, FeedbackDraftRequest{NodeData: payload}); err != nil {
				t.Fatal("saving hidden draft values failed", err)
			}
			if row.Stage != "processing" || row.CurrentStep != "suggestion_evaluation" || string(row.NodeResultValidity) != beforeValidity {
				t.Fatal("saving draft changed workflow or formal pointers")
			}
			for _, expectedConclusion := range []string{conclusion, "有效建议"} {
				if expectedConclusion == "有效建议" {
					if err := applyFeedbackDraft(row, FeedbackDraftRequest{NodeData: json.RawMessage(`{"suggestionEvaluation":{"conclusion":"有效建议"}}`)}); err != nil {
						t.Fatal(err)
					}
				}
				var data map[string]map[string]any
				if err := json.Unmarshal(row.NodeData, &data); err != nil {
					t.Fatal(err)
				}
				values := data["suggestionEvaluation"]
				if values["conclusion"] != expectedConclusion || values["suggestionType"] != nil || values["priority"] != nil || values["complexity"] != nil || values["reply"] != "回复" {
					t.Fatal("hidden values were restored unexpectedly", values)
				}
			}
		})
	}
}
