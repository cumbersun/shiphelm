package logic

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/templaterules"

	"github.com/google/uuid"
)

const qualityReviewTitlePrefix = "质量审查 · "

// ensureQualityReviewWorkItemForSourceInTx owns the PostgreSQL one-to-one
// projection. The caller must use the same transaction-bound service that
// inserted the ordinary source work item.
func (s *WorkItemService) ensureQualityReviewWorkItemForSourceInTx(source *model.WorkItems) (*model.WorkItems, error) {
	if source == nil || s == nil || s.svcCtx == nil || s.svcCtx.WorkItemsModel == nil ||
		source.WorkItemType == review.WorkItemTypeReview || source.WorkItemType == "bug" {
		return nil, nil
	}
	node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, source.RequirementNodeId)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	if !strings.EqualFold(strings.TrimSpace(node.NodeCode), review.QualityNodeCode) {
		return nil, nil
	}
	eligible, err := s.isQualityReviewSourceRuleEligible(node, source)
	if err != nil {
		return nil, err
	}
	if !eligible {
		return nil, nil
	}

	existing, err := s.svcCtx.WorkItemsModel.FindReviewBySource(s.ctx, source.Id)
	if err != nil && err != model.ErrNotFound {
		return nil, err
	}
	if existing != nil {
		return existing, s.syncQualityReviewMetadataInTx(existing, source)
	}

	extra, err := json.Marshal(review.ReviewExtra{Review: review.WorkItemReviewMeta{
		ReviewType: review.TypeRequirementQuality, SystemManaged: true, DisplayInFlow: true,
		FlowPosition: "AFTER_PARENT_NODE", BlocksNextNode: false,
	}})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	item := &model.WorkItems{
		Id:                uuid.NewString(),
		RequirementId:     source.RequirementId,
		RequirementNodeId: source.RequirementNodeId,
		SourceWorkItemId:  sql.NullString{String: source.Id, Valid: true},
		WorkItemType:      review.WorkItemTypeReview,
		Title:             qualityReviewTitle(source.Title),
		Description:       "",
		AssigneeUserId:    source.AssigneeUserId,
		Status:            qualityReviewStatusForSource(source.Status),
		Extra:             string(extra),
		CreatedAt:         now,
		UpdatedAt:         now,
		CreatedBy:         source.CreatedBy,
		UpdatedBy:         source.UpdatedBy,
	}
	if strings.EqualFold(source.Status, "completed") {
		item.StartedAt = sql.NullTime{Time: now, Valid: true}
	}
	if _, err := s.svcCtx.WorkItemsModel.Insert(s.ctx, item); err != nil {
		return nil, fmt.Errorf("create quality review for source work item %s: %w", source.Id, err)
	}
	return item, nil
}

func (s *WorkItemService) isQualityReviewSourceRuleEligible(node *model.RequirementNodes, source *model.WorkItems) (bool, error) {
	// Only newly created manual workflow tasks carry this marker. Historical
	// manual tasks retain their review behavior and generated-task lifecycle.
	if source != nil {
		var extra map[string]json.RawMessage
		if json.Unmarshal([]byte(source.Extra), &extra) == nil {
			var key string
			if json.Unmarshal(extra[manualWorkflowRuleKey], &key) == nil && strings.TrimSpace(key) != "" {
				return false, nil
			}
		}
	}
	if node == nil || source == nil || !source.SourceTaskRuleKey.Valid || !node.DefaultTaskRules.Valid {
		return true, nil
	}
	// The rule owns the task's business role. Do not infer it from the assignee,
	// because one user may participate as both PD and UI on the same requirement.
	ruleKey := strings.TrimSpace(source.SourceTaskRuleKey.String)
	if ruleKey == "" {
		return true, nil
	}
	rules, err := templaterules.Parse(json.RawMessage(node.DefaultTaskRules.String))
	if err != nil {
		return false, err
	}
	for _, rule := range rules {
		if strings.TrimSpace(rule.RuleKey) != ruleKey {
			continue
		}
		if rule.WorkflowPublicationID != "" {
			return false, nil
		}
		if s.svcCtx.RolesModel == nil {
			return false, fmt.Errorf("resolve quality review source role %s: roles model is not configured", rule.RoleID)
		}
		role, err := s.svcCtx.RolesModel.FindOne(s.ctx, rule.RoleID)
		if err != nil {
			return false, fmt.Errorf("resolve quality review source role %s: %w", rule.RoleID, err)
		}
		return !strings.EqualFold(strings.TrimSpace(role.RoleKey), "UI"), nil
	}
	return true, nil
}

func (s *WorkItemService) syncQualityReviewMetadataInTx(item, source *model.WorkItems) error {
	if item == nil || source == nil {
		return nil
	}
	return s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(`
		UPDATE work_items
		SET title = ?, assignee_user_id = ?, updated_at = ?, updated_by = ?
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, qualityReviewTitle(source.Title), source.AssigneeUserId, time.Now().UTC(), source.UpdatedBy, item.Id).Error
}

func (s *WorkItemService) syncQualityReviewSourceStateInTx(source *model.WorkItems, previousStatus string) (string, bool, bool, error) {
	item, err := s.ensureQualityReviewWorkItemForSourceInTx(source)
	if err != nil || item == nil {
		return "", false, false, err
	}
	becameCompleted := !strings.EqualFold(previousStatus, "completed") && strings.EqualFold(source.Status, "completed")
	leftCompleted := strings.EqualFold(previousStatus, "completed") && !strings.EqualFold(source.Status, "completed")
	if !becameCompleted && !leftCompleted {
		return item.Id, false, false, nil
	}
	now := time.Now().UTC()
	if becameCompleted {
		err = s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(`
			UPDATE work_items SET status = 'in_progress', started_at = COALESCE(started_at, ?),
				completed_at = NULL, updated_at = ?, updated_by = ?
			WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		`, now, now, source.UpdatedBy, item.Id).Error
	} else {
		err = s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(`
			UPDATE work_items SET status = 'pending', started_at = NULL, completed_at = NULL,
				updated_at = ?, updated_by = ?
			WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		`, now, source.UpdatedBy, item.Id).Error
	}
	return item.Id, becameCompleted, leftCompleted, err
}

func (s *WorkItemService) softDeleteQualityReviewForSourceInTx(source *model.WorkItems) (string, error) {
	if source == nil || s == nil || s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return "", nil
	}
	var row struct {
		ID string `gorm:"column:id"`
	}
	if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Raw(`
		SELECT id FROM work_items
		WHERE source_work_item_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		LIMIT 1
	`, source.Id).Scan(&row).Error; err != nil || row.ID == "" {
		return "", err
	}
	if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(`
		UPDATE work_items SET deleted_at = now(), updated_at = now()
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, row.ID).Error; err != nil {
		return "", err
	}
	return row.ID, nil
}

func qualityReviewTitle(sourceTitle string) string {
	return qualityReviewTitlePrefix + strings.TrimSpace(sourceTitle)
}

func qualityReviewStatusForSource(sourceStatus string) string {
	if strings.EqualFold(strings.TrimSpace(sourceStatus), "completed") {
		return "in_progress"
	}
	return "pending"
}
