package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// Only the publication pinned into the requirement's own rule snapshot selects
// the new path. Never consult the current template, members, or task existence.
const requirementHasPublishedWorkflowSQL = `EXISTS (
 SELECT 1 FROM requirement_nodes workflow_node
 CROSS JOIN LATERAL jsonb_array_elements(
  CASE WHEN jsonb_typeof(workflow_node.default_task_rules::jsonb) = 'array'
   THEN workflow_node.default_task_rules::jsonb ELSE '[]'::jsonb END
 ) workflow_rule
 WHERE workflow_node.requirement_id::text = %s
 AND NULLIF(BTRIM(workflow_rule ->> 'workflowPublicationId'), '') IS NOT NULL
)`

// alias is a compile-time SQL table alias, never user input. Keep other review
// types and their existing gates unchanged.
func legacyInfoReviewApplicableSQL(alias string) string {
	return "(" + alias + ".extra #>> '{review,reviewType}' IS DISTINCT FROM 'REQUIREMENT_INFO_REVIEW' OR NOT " +
		fmt.Sprintf(requirementHasPublishedWorkflowSQL, alias+".requirement_id::text") + ")"
}

func newRequirementReviewService(svcCtx *svc.ServiceContext) *review.Service {
	if svcCtx == nil {
		return review.NewService(nil, nil, nil, review.DefaultAttemptTimeout)
	}
	conf := svcCtx.Conf().RequirementReviewAI
	timeout := time.Duration(conf.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = review.DefaultAttemptTimeout
	}
	client := review.NewLimenClient(review.LimenConfig{
		SandboxBaseURL: svcCtx.Conf().Limen.SandboxBaseURL,
		BaseURL:        conf.BaseURL, AssistantID: conf.AssistantID, ModelName: conf.ModelName, Token: conf.LimenToken,
		TimeoutSeconds: conf.TimeoutSeconds, DebugLogPayloads: conf.DebugLogPayloads,
	})
	return review.NewService(svcCtx.DefaultDB, svcCtx.MongoDB, client, timeout)
}

// ensureRequirementReviewWorkItemsInTx creates system review tasks after the
// template nodes and ordinary work items exist. The caller owns the PG txn.
func (l *LifecycleAPILogic) ensureRequirementReviewWorkItemsInTx(requirementID, creatorID string, template *repo.RequirementTemplate) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || template == nil || !template.IsDefault {
		return nil
	}
	var usesWorkflow bool
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw("SELECT "+fmt.Sprintf(requirementHasPublishedWorkflowSQL, "?"), requirementID).Scan(&usesWorkflow).Error; err != nil {
		return err
	}
	if usesWorkflow {
		return nil
	}
	type spec struct {
		nodeCode   string
		title      string
		reviewType string
		blocksNext bool
	}
	specs := []spec{{review.InfoNodeCode, review.InfoTitle, review.TypeRequirementInfo, true}}
	now := time.Now().UTC()
	for _, item := range specs {
		var nodeID string
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
			SELECT id FROM requirement_nodes
			WHERE requirement_id = ? AND node_code = ? AND deleted_at IS NULL
			ORDER BY created_at ASC LIMIT 1
		`, requirementID, item.nodeCode).Scan(&nodeID).Error; err != nil {
			return err
		}
		if strings.TrimSpace(nodeID) == "" {
			return fmt.Errorf("default product requirement template is missing node %s", item.nodeCode)
		}
		extra, err := json.Marshal(review.ReviewExtra{Review: review.WorkItemReviewMeta{
			ReviewType: item.reviewType, SystemManaged: true, DisplayInFlow: true,
			FlowPosition: "AFTER_PARENT_NODE", BlocksNextNode: item.blocksNext,
		}})
		if err != nil {
			return err
		}
		workItemID := uuid.New().String()
		result := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
			INSERT INTO work_items (
				id, requirement_id, requirement_node_id, work_item_type, title,
				assignee_user_id, status, extra, created_at, updated_at, created_by, updated_by
			)
			SELECT ?, ?, ?, 'review', ?, NULLIF(?, '')::uuid, 'pending', ?::jsonb, ?, ?, NULLIF(?, '')::uuid, NULLIF(?, '')::uuid
			WHERE NOT EXISTS (
				SELECT 1 FROM work_items
				WHERE requirement_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
				  AND extra #>> '{review,reviewType}' = ?
			)
		`, workItemID, requirementID, nodeID, item.title, creatorID, string(extra), now, now, creatorID, creatorID, requirementID, item.reviewType)
		if result.Error != nil {
			return fmt.Errorf("create %s work item: %w", item.reviewType, result.Error)
		}
	}
	return nil
}

// triggerInitialRequirementReviewInTx covers template nodes such as start_1
// that are born completed and therefore never pass through an explicit node
// completion endpoint during requirement creation.
func (l *LifecycleAPILogic) triggerInitialRequirementReviewInTx(requirementID, actorID string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil {
		return nil
	}
	nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		if node == nil || node.NodeCode != review.InfoNodeCode {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(node.Status))
		if status != "done" && status != "completed" {
			return nil
		}
		completedAt := node.UpdatedAt.UTC()
		if node.CompletedAt.Valid {
			completedAt = node.CompletedAt.Time.UTC()
		}
		return l.handleCompletedNodeReviewInTx(node, actorID, completedAt)
	}
	return nil
}

type requirementReviewWorkItem struct {
	ID         string `gorm:"column:id"`
	Status     string `gorm:"column:status"`
	ReviewType string `gorm:"column:review_type"`
	BlocksNext bool   `gorm:"column:blocks_next"`
}

func hasIncompleteRequirementCompletionReview(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) (bool, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return false, nil
	}
	var count int64
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT COUNT(*)
		FROM work_items
		WHERE requirement_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		  AND status <> 'completed'
          AND `+legacyInfoReviewApplicableSQL("work_items")+`
		  AND (
		    COALESCE((extra #>> '{review,blocksNextNode}')::boolean, false) = true
		    OR extra #>> '{review,reviewType}' = ?
		  )
	`, requirementID, review.TypeRequirementQuality).Scan(&count).Error
	return count > 0, err
}

func (l *LifecycleAPILogic) handleCompletedNodeReviewInTx(node *model.RequirementNodes, actorID string, completedAt time.Time) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || node == nil {
		return nil
	}
	var item requirementReviewWorkItem
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id, status,
		       extra #>> '{review,reviewType}' AS review_type,
		       COALESCE((extra #>> '{review,blocksNextNode}')::boolean, false) AS blocks_next
		FROM work_items
		WHERE requirement_node_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
          AND `+legacyInfoReviewApplicableSQL("work_items")+`
		ORDER BY created_at ASC LIMIT 1
	`, node.Id).Scan(&item).Error; err != nil {
		return err
	}
	if item.ID == "" || item.ReviewType != review.TypeRequirementInfo {
		return nil
	}
	if !l.svcCtx.Conf().RequirementReviewAI.Enabled {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
			UPDATE work_items
			SET status = 'completed', completed_at = ?, updated_at = ?, updated_by = NULLIF(?, '')::uuid
			WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		`, completedAt, completedAt, actorID, item.ID).Error; err != nil {
			return err
		}
		contextValue, err := json.Marshal(map[string]any{
			"requirementId":     node.RequirementId,
			"workItemId":        item.ID,
			"reviewType":        review.TypeRequirementInfo,
			"completionVersion": completedAt.UTC().Format(time.RFC3339Nano),
			"reason":            "AI_DISABLED",
		})
		if err != nil {
			return err
		}
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
			INSERT INTO audit_logs (
				resource_type, resource_id, action_type, actor_id, actor_name,
				actor_ip, prev_state, context, created_at
			)
			SELECT 'REQUIREMENT', ?, 'REQUIREMENT_INFO_REVIEW_AUTO_PASSED',
			       NULLIF(?, '')::uuid, NULL, NULL, '{"workItemStatus":"pending"}'::jsonb, ?::jsonb, ?
			WHERE NOT EXISTS (
				SELECT 1 FROM audit_logs
				WHERE action_type = 'REQUIREMENT_INFO_REVIEW_AUTO_PASSED'
				  AND context ->> 'workItemId' = ?
				  AND context ->> 'completionVersion' = ?
			)
		`, node.RequirementId, actorID, string(contextValue), completedAt, item.ID, completedAt.UTC().Format(time.RFC3339Nano)).Error; err != nil {
			return err
		}
		if row, extra, err := l.loadRequirementRow(node.RequirementId); err == nil {
			l.autoCompleteRequirementWhenAllCardsDone(node.RequirementId, row, extra)
		} else {
			return err
		}
		refreshCurrentVisibleNode(l.ctx, l.svcCtx, node.RequirementId)
		return nil
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE work_items
		SET status = 'in_progress', started_at = COALESCE(started_at, ?), completed_at = NULL,
		    updated_at = ?, updated_by = NULLIF(?, '')::uuid
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, completedAt, completedAt, actorID, item.ID).Error; err != nil {
		return err
	}
	// Keep the formal phase anchored to the completed parent until confirmation.
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE requirements r
		SET current_phase_code = rp.phase_code, updated_at = ?
		FROM requirement_phases rp
		WHERE r.id = ? AND rp.id = ? AND rp.deleted_at IS NULL
	`, completedAt, node.RequirementId, node.RequirementPhaseId).Error; err != nil {
		return err
	}
	input := review.TriggerInput{
		SkipAutomaticAI: l.svcCtx.Config.RequirementReviewAI.ShouldSkipInfoReview(actorID),
		RequirementID:   node.RequirementId, WorkItemID: item.ID, RequirementNodeID: node.Id,
		NodeCode: node.NodeCode, CompletedAt: completedAt, CompletionVersion: completedAt.UTC().Format(time.RFC3339Nano), ActorUserID: actorID,
	}
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		if err := newRequirementReviewService(run.svcCtx).TriggerAsync(input); err != nil {
			logx.WithContext(context.Background()).Errorf("[requirement-review] initialize failed requirement=%s workItem=%s err=%v", input.RequirementID, input.WorkItemID, err)
		}
		refreshCurrentVisibleNode(context.Background(), run.svcCtx, input.RequirementID)
	})
	return nil
}

func loadReviewWorkItemByNode(ctx context.Context, svcCtx *svc.ServiceContext, nodeID string) (*requirementReviewWorkItem, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return nil, nil
	}
	var item requirementReviewWorkItem
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT id, status, extra #>> '{review,reviewType}' AS review_type,
		       COALESCE((extra #>> '{review,blocksNextNode}')::boolean, false) AS blocks_next
		FROM work_items WHERE requirement_node_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		  AND extra #>> '{review,reviewType}' = ?
          AND `+legacyInfoReviewApplicableSQL("work_items")+`
		ORDER BY created_at ASC LIMIT 1
	`, nodeID, review.TypeRequirementInfo).Scan(&item).Error
	if err != nil || item.ID == "" {
		return nil, err
	}
	return &item, nil
}

func (l *LifecycleAPILogic) resetNodeReviewForRollbackInTx(nodeID, actorID string, now time.Time) error {
	item, err := loadReviewWorkItemByNode(l.ctx, l.svcCtx, nodeID)
	if err != nil || item == nil {
		return err
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE work_items
		SET status = 'pending', started_at = NULL, completed_at = NULL,
		    updated_at = ?, updated_by = NULLIF(?, '')::uuid
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, now, actorID, item.ID).Error; err != nil {
		return err
	}
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		if err := newRequirementReviewService(run.svcCtx).SupersedeBefore(context.Background(), item.ID, now); err != nil {
			logx.WithContext(context.Background()).Errorf("[requirement-review] supersede failed workItem=%s err=%v", item.ID, err)
		}
	})
	return nil
}

func (l *LifecycleAPILogic) supersedeRequirementReviewsAfterCommit(requirementID string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil
	}
	var rows []struct {
		ID string `gorm:"column:id"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id FROM work_items
		WHERE requirement_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, requirementID).Scan(&rows).Error; err != nil {
		return err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if id := strings.TrimSpace(row.ID); id != "" {
			ids = append(ids, id)
		}
	}
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := supersedeReviewsIfTerminal(ctx, run.svcCtx, requirementID, ids); err != nil {
			logx.WithContext(ctx).Errorf("[requirement-review] supersede on terminal requirement failed requirement=%s err=%v", requirementID, err)
		}
	})
	return nil
}
