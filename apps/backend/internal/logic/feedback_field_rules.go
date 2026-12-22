package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

// This is the same mandatory data enforced by applyFeedbackWorkflow. Draft
// values only select conditional fields; they never prove submission validity.
func feedbackActionRequiredFields(row *repo.FeedbackTicketRecord, action string) ([]string, error) {
	fields := []string{}
	switch action {
	case "accept":
		fields = []string{"acceptorUserIds"}
	case "submit_issue_evaluation":
		var draft types.FeedbackIssueNodeData
		if err := decodeFeedbackStored(row.NodeData, &draft); err != nil {
			return nil, err
		}
		fields = []string{"issueEvaluation.engineeringConclusion", "issueEvaluation.comment"}
		if value := draft.IssueEvaluation; value != nil {
			switch feedbackConclusion(value.EngineeringConclusion) {
			case "确认 Bug":
				fields = append(fields, "issueEvaluation.issueType")
			}
		}
	case "submit_processing":
		if row.FeedbackType == "suggestion" {
			var draft types.FeedbackSuggestionNodeData
			if err := decodeFeedbackStored(row.NodeData, &draft); err != nil {
				return nil, err
			}
			fields = []string{"suggestionEvaluation.conclusion"}
			conclusion := ""
			if draft.SuggestionEvaluation != nil {
				conclusion = feedbackConclusion(draft.SuggestionEvaluation.Conclusion)
			}
			if conclusion == "无法判断" || conclusion == "无效建议" {
				fields = append(fields, "suggestionEvaluation.reply")
			}
			if conclusion == "有效建议" {
				fields = append(fields, "suggestionEvaluation.suggestionType", "suggestionEvaluation.priority", "suggestionEvaluation.complexity")
			}
		}
	case "close":
		if row.FeedbackType == "suggestion" {
			fields = []string{"review.timeliness", "review.accuracy", "review.resolutionRate"}
		} else {
			fields = []string{"review.timeliness.result", "review.analysis.result", "review.accuracy.result", "review.reasonableness.result", "review.productSuggestion"}
		}
		var data struct {
			Review map[string]json.RawMessage `json:"review"`
		}
		if err := json.Unmarshal(row.NodeData, &data); err != nil {
			return nil, err
		}
		for _, key := range []string{"timeliness", "analysis", "accuracy", "resolutionRate", "reasonableness"} {
			choice, description := "", "review."+key+"Description"
			if row.FeedbackType == "suggestion" {
				_ = json.Unmarshal(data.Review[key], &choice)
			} else {
				var dimension types.FeedbackQualityDimension
				_ = json.Unmarshal(data.Review[key], &dimension)
				if dimension.Result != nil {
					choice = *dimension.Result
				}
				description = "review." + key + ".problemDescription"
			}
			if choice == "持续提升" || choice == "修正回复" {
				fields = append(fields, description)
			}
		}
	case "confirm_pass", "return_processing":
		fields = []string{"confirmation.completed"}
		if row.FeedbackType == "issue" || action == "return_processing" {
			fields = append(fields, "confirmation.comment")
		}
	case "suspend":
		fields = []string{"suspendReason", "nextFollowUpAt"}
		if row.FeedbackType == "suggestion" {
			fields = append(fields, "suggestionEvaluation.conclusion")
			var draft types.FeedbackSuggestionNodeData
			if err := decodeFeedbackStored(row.NodeData, &draft); err != nil {
				return nil, err
			}
			if draft.SuggestionEvaluation != nil && feedbackConclusion(draft.SuggestionEvaluation.Conclusion) == "无法判断" {
				fields = append(fields, "suggestionEvaluation.reply")
			}
		}
	}
	if (action == "submit_processing" || action == "submit_issue_evaluation") && feedbackAssessmentNeedsLinks(row) {
		fields = append(fields, "links")
	}
	return fields, nil
}

func feedbackActionAllowedFieldValues(row *repo.FeedbackTicketRecord, action string) map[string][]string {
	if action == "suspend" && row.FeedbackType == "suggestion" {
		return map[string][]string{"suggestionEvaluation.conclusion": {"有效建议", "无法判断"}}
	}
	return nil
}
