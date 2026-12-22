package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
)

func feedbackAssessmentNeedsLinks(row *repo.FeedbackTicketRecord) bool {
	var modules map[string]map[string]any
	if json.Unmarshal(row.NodeData, &modules) != nil {
		return false
	}
	if row.FeedbackType == "issue" {
		return modules["issueEvaluation"]["engineeringConclusion"] == "确认 Bug"
	}
	v := modules["suggestionEvaluation"]
	if v["conclusion"] != "有效建议" {
		return false
	}
	switch v["suggestionType"] {
	case "功能优化", "交互优化", "文案优化", "新增功能":
		return true
	}
	return false
}
func (l *LifecycleAPILogic) validateFeedbackSubmissionLinks(row *repo.FeedbackTicketRecord) error {
	if !feedbackAssessmentNeedsLinks(row) {
		return nil
	}
	links, err := l.svcCtx.FeedbackRepo.Links(l.ctx, row.ID)
	if err != nil {
		return err
	}
	if len(links) == 0 {
		if row.FeedbackType == "suggestion" {
			return feedbackFieldError("links", "请至少关联一个需求")
		}
		return feedbackFieldError("links", "请至少关联一个 Bug")
	}
	for _, link := range links {
		kind, id := "bug", link.BugID
		if row.FeedbackType == "suggestion" {
			kind, id = "requirement", link.RequirementID
		}
		if id == nil {
			return ErrFeedbackAssociationScope
		}
		if err := l.validateFeedbackAssociationTarget(row, kind, *id, feedbackLinkSaved); err != nil {
			return err
		}
	}
	return nil
}

// The caller holds the feedback row lock: clearing links and changing assessment
// share one transaction, version check and idempotency receipt.
func (l *LifecycleAPILogic) reconcileFeedbackAssessmentLinks(before, after *repo.FeedbackTicketRecord, confirmed bool) error {
	if feedbackAssessmentNeedsLinks(after) {
		if confirmed {
			return ErrFeedbackActionRequest
		}
		return nil
	}
	if string(before.NodeData) == string(after.NodeData) {
		if confirmed {
			return ErrFeedbackActionRequest
		}
		return nil
	}
	// Only changing the assessment may clear relations, never a confirmation/review edit.
	var oldModules, newModules map[string]json.RawMessage
	json.Unmarshal(before.NodeData, &oldModules)
	json.Unmarshal(after.NodeData, &newModules)
	key := "suggestionEvaluation"
	if after.FeedbackType == "issue" {
		key = "issueEvaluation"
	}
	if string(oldModules[key]) == string(newModules[key]) {
		if confirmed {
			return ErrFeedbackActionRequest
		}
		return nil
	}
	links, err := l.svcCtx.FeedbackRepo.Links(l.ctx, after.ID)
	if err != nil {
		return err
	}
	if len(links) == 0 {
		return nil
	}
	if !confirmed {
		return feedbackFieldError("links", "请先确认解除关联，再切换处理结论或建议类型")
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	for _, link := range links {
		if err := l.svcCtx.FeedbackRepo.DeleteLink(l.ctx, after.ID, link.ID, actor); err != nil {
			return err
		}
	}
	return nil
}
