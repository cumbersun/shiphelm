package logic

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"

	"gorm.io/gorm"
)

const devIntegrationNodeTitle = "开发联调"

func isDevIntegrationNodeTitle(title string) bool {
	return strings.TrimSpace(title) == devIntegrationNodeTitle
}

type devFollowWorkItem struct {
	ID             string `gorm:"column:id"`
	RequirementID  string `gorm:"column:requirement_id"`
	NodeID         string `gorm:"column:requirement_node_id"`
	WorkItemType   string `gorm:"column:work_item_type"`
	Title          string `gorm:"column:title"`
	Description    string `gorm:"column:description"`
	Status         string `gorm:"column:status"`
	ReleaseTag     string `gorm:"column:release_tag"`
	NodeTitle      string `gorm:"column:node_title"`
	AssigneeUserID string `gorm:"column:assignee_user_id"`
}

// cascadeDevIntegrationAssignee 开发联调任务改负责人时，把后续节点上同一负责人的任务改成同一人。
func (s *WorkItemService) cascadeDevIntegrationAssignee(source *model.WorkItems, newAssignee string) error {
	followers, err := s.listDevIntegrationFollowers(source)
	if err != nil || len(followers) == 0 {
		return err
	}
	newAssignee = strings.TrimSpace(newAssignee)
	now := time.Now().UTC()
	updatedBy := strings.TrimSpace(s.getCurrentUserID())
	var updatedByArg interface{}
	if updatedBy != "" {
		updatedByArg = updatedBy
	}
	for _, item := range followers {
		before := devFollowWorkItemModel(item)
		after := *before
		after.AssigneeUserId = sql.NullString{String: newAssignee, Valid: newAssignee != ""}
		after.UpdatedAt = now
		if updatedBy != "" {
			after.UpdatedBy = sql.NullString{String: updatedBy, Valid: true}
		}
		if isReleaseNodeTitle(item.NodeTitle) {
			after.ReleaseTag = resolveWorkItemReleaseTagForAssignee(s.ctx, s.svcCtx, item.NodeTitle, newAssignee)
			var tagArg interface{}
			if after.ReleaseTag.Valid {
				tagArg = after.ReleaseTag.String
			}
			if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(
				`UPDATE work_items SET assignee_user_id = ?, release_tag = ?, updated_at = ?, updated_by = ? WHERE id = ? AND deleted_at IS NULL`,
				newAssignee, tagArg, now, updatedByArg, item.ID,
			).Error; err != nil {
				return err
			}
		} else if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(
			`UPDATE work_items SET assignee_user_id = ?, updated_at = ?, updated_by = ? WHERE id = ? AND deleted_at IS NULL`,
			newAssignee, now, updatedByArg, item.ID,
		).Error; err != nil {
			return err
		}
		if err := enqueueWorkItemPatchActivityEvents(s.ctx, s.svcCtx, before, &after); err != nil {
			return err
		}
		if err := s.enqueueTaskProgressPatch(&after, []string{"ASSIGNEE_USER_ID"}); err != nil {
			return err
		}
		if err := s.publishWorkItemWebhookEvent(&after, s.workItemWebhookContext("work_item.updated", &after)); err != nil {
			return fmt.Errorf("failed to queue work_item.updated webhook event: %w", err)
		}
		publishWorkItemWebhookEventAsync(s.ctx, s.svcCtx, &after, s.workItemWebhookContext("work_item.updated", &after))
	}
	return nil
}

// Deleting an unfinished task added after its development node closed should
// preserve both the downstream work and the node's original completion.
func (s *WorkItemService) isPostCompletionDevTask(wi *model.WorkItems) (bool, error) {
	if wi.WorkItemType != "requirement" || (wi.Status != "pending" && wi.Status != "in_progress") ||
		wi.RequirementNodeId == "" || wi.CreatedAt.IsZero() || s.svcCtx.RequirementNodesModel == nil {
		return false, nil
	}
	node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, wi.RequirementNodeId)
	if errors.Is(err, model.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return node != nil && !node.DeletedAt.Valid && node.RequirementId == wi.RequirementId &&
		isDevIntegrationNodeTitle(node.Title) && node.Status == "done" &&
		node.CompletedAt.Valid && wi.CreatedAt.After(node.CompletedAt.Time), nil
}

// cascadeDevIntegrationDelete 开发联调任务删除时，一并删除后续节点上同一负责人的任务。
// 后续任务已完成或已有产物时，本次删除失败，由外层事务回滚。
func (s *WorkItemService) cascadeDevIntegrationDelete(source *model.WorkItems) error {
	followers, err := s.listDevIntegrationFollowers(source)
	if err != nil || len(followers) == 0 {
		return err
	}
	for _, item := range followers {
		if err := s.CheckWorkItemDeletion(item.ID); err != nil {
			return fmt.Errorf("后续节点存在相同负责人的任务，无法删除：%s", err.Error())
		}
	}
	now := time.Now().UTC()
	seenNodes := make(map[string]struct{})
	for _, item := range followers {
		if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(
			`UPDATE work_items SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
			now, now, item.ID,
		).Error; err != nil {
			return err
		}
		row := devFollowWorkItemModel(item)
		row.DeletedAt = sql.NullTime{Time: now, Valid: true}
		row.UpdatedAt = now
		reviewID, err := s.softDeleteQualityReviewForSourceInTx(row)
		if err != nil {
			return err
		}
		if reviewID != "" {
			deletedReviewID := reviewID
			run := func(committed *LifecycleAPILogic) {
				if committed != nil {
					DeleteQualityReviewAfterCommit(committed.svcCtx, deletedReviewID)
				}
			}
			if s.afterCommit != nil {
				*s.afterCommit = append(*s.afterCommit, run)
			} else {
				run(NewLifecycleAPILogic(s.ctx, s.svcCtx))
			}
		}
		if err := s.publishWorkItemWebhookEvent(row, s.workItemWebhookContext("work_item.deleted", row)); err != nil {
			return err
		}
		publishWorkItemWebhookEventAsync(s.ctx, s.svcCtx, row, s.workItemWebhookContext("work_item.deleted", row))
		nodeID := strings.TrimSpace(item.NodeID)
		if nodeID == "" {
			continue
		}
		if _, ok := seenNodes[nodeID]; ok {
			continue
		}
		seenNodes[nodeID] = struct{}{}
		if err := s.syncNodeStatusFromWorkItems(row); err != nil {
			return err
		}
	}
	return nil
}

func (s *WorkItemService) listDevIntegrationFollowers(source *model.WorkItems) ([]devFollowWorkItem, error) {
	if s == nil || s.svcCtx == nil || s.svcCtx.DefaultDB == nil || source == nil {
		return nil, nil
	}
	if source.WorkItemType == review.WorkItemTypeReview || source.WorkItemType == "bug" {
		return nil, nil
	}
	requirementID := strings.TrimSpace(source.RequirementId)
	nodeID := strings.TrimSpace(source.RequirementNodeId)
	assigneeID := strings.TrimSpace(nullableString(source.AssigneeUserId))
	sourceID := strings.TrimSpace(source.Id)
	if requirementID == "" || nodeID == "" || assigneeID == "" || sourceID == "" {
		return nil, nil
	}
	var title string
	err := s.svcCtx.DefaultDB.WithContext(s.ctx).Raw(
		`SELECT title FROM requirement_nodes WHERE id::text = ? AND deleted_at IS NULL`, nodeID,
	).Scan(&title).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !isDevIntegrationNodeTitle(title) {
		return nil, nil
	}
	var followers []devFollowWorkItem
	err = s.svcCtx.DefaultDB.WithContext(s.ctx).Raw(`
		SELECT wi.id, wi.requirement_id, wi.requirement_node_id, wi.work_item_type, wi.title,
		       COALESCE(wi.description, '') AS description, wi.status, COALESCE(wi.release_tag, '') AS release_tag,
		       wi.assignee_user_id, rn.title AS node_title
		FROM work_items wi
		JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.deleted_at IS NULL
		JOIN requirement_phases rp ON rp.id = rn.requirement_phase_id AND rp.deleted_at IS NULL
		WHERE wi.requirement_id = ?
		  AND wi.assignee_user_id = ?
		  AND wi.deleted_at IS NULL
		  AND wi.work_item_type = 'requirement'
		  AND wi.id <> ?
		  AND rn.id::text <> ?
		  AND (rp.phase_order, rn.sort_order) > (
		    SELECT rp_src.phase_order, rn_src.sort_order
		    FROM requirement_nodes rn_src
		    JOIN requirement_phases rp_src ON rp_src.id = rn_src.requirement_phase_id AND rp_src.deleted_at IS NULL
		    WHERE rn_src.id::text = ? AND rn_src.deleted_at IS NULL
		  )
	`, requirementID, assigneeID, sourceID, nodeID, nodeID).Scan(&followers).Error
	if err != nil {
		return nil, err
	}
	return followers, nil
}

func devFollowWorkItemModel(item devFollowWorkItem) *model.WorkItems {
	wi := &model.WorkItems{
		Id:                item.ID,
		RequirementId:     item.RequirementID,
		RequirementNodeId: item.NodeID,
		WorkItemType:      item.WorkItemType,
		Title:             item.Title,
		Description:       item.Description,
		Status:            item.Status,
		AssigneeUserId:    sql.NullString{String: item.AssigneeUserID, Valid: strings.TrimSpace(item.AssigneeUserID) != ""},
	}
	if tag := strings.TrimSpace(item.ReleaseTag); tag != "" {
		wi.ReleaseTag = sql.NullString{String: tag, Valid: true}
	}
	return wi
}
