package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// resolveRequirementReviewResult reuses the complete work-item read for the detail
// response. Only visible external-review nodes contribute to the sidebar result.
func resolveRequirementReviewResult(requirementID string, phases []types.LifecyclePhase, items []*model.WorkItems) string {
	hasUnreviewed := false
	reviewNodes := make(map[string]bool)
	for _, phase := range phases {
		if phase.PhaseCode != "REVIEW" {
			continue
		}
		for _, card := range phase.Cards {
			if !card.Visible {
				continue
			}
			switch card.Status {
			case "pending", "active", "terminated", "done":
				reviewNodes[card.RequirementNodeID] = false
			default:
				hasUnreviewed = true
			}
		}
	}
	if len(reviewNodes) == 0 {
		return "unreviewed"
	}
	for _, item := range items {
		if item == nil || item.DeletedAt.Valid || item.RequirementId != requirementID ||
			item.WorkItemType != "requirement" || !item.TaskKind.Valid || item.TaskKind.String != "operation" ||
			!item.TaskSubType.Valid || item.TaskSubType.String != "review" {
			continue
		}
		if _, included := reviewNodes[item.RequirementNodeId]; !included {
			continue
		}
		reviewNodes[item.RequirementNodeId] = true
		if !item.ReviewResult.Valid {
			hasUnreviewed = true
			continue
		}
		switch item.ReviewResult.String {
		case "failed":
			return "failed"
		case "passed":
		default:
			hasUnreviewed = true
		}
	}
	for _, hasReviewTask := range reviewNodes {
		if !hasReviewTask {
			return "unreviewed"
		}
	}
	if hasUnreviewed {
		return "unreviewed"
	}
	return "passed"
}

// applyRequirementReviewResultPatch 侧栏编辑入口：不写 requirements，批量回写 REVIEW 阶段外审任务。
// 读侧仍走 resolveRequirementReviewResult，保持不变。
func (l *LifecycleAPILogic) applyRequirementReviewResultPatch(requirementID string, patch types.NullableString) error {
	if !patch.Set {
		return nil
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return fmt.Errorf("requirement id is required")
	}
	var reviewResult any
	clearing := false
	if patch.Null || strings.TrimSpace(patch.Value) == "" || strings.EqualFold(strings.TrimSpace(patch.Value), "unreviewed") {
		reviewResult = nil
		clearing = true
	} else {
		value := strings.ToLower(strings.TrimSpace(patch.Value))
		if value != "passed" && value != "failed" {
			return fmt.Errorf("invalid reviewResult: must be passed, failed, unreviewed, or null")
		}
		reviewResult = value
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("database unavailable")
	}
	now := time.Now().UTC()
	exec := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
UPDATE work_items AS wi
SET review_result = ?, updated_at = ?
FROM requirement_nodes AS rn
JOIN requirement_phases AS rp ON rp.id = rn.requirement_phase_id AND rp.deleted_at IS NULL
WHERE wi.requirement_id = ?
  AND wi.requirement_node_id = rn.id::text
  AND wi.work_item_type = 'requirement'
  AND wi.task_kind = 'operation'
  AND wi.task_sub_type = 'review'
  AND wi.deleted_at IS NULL
  AND rn.deleted_at IS NULL
  AND rn.requirement_id = ?
  AND upper(trim(rp.phase_code)) = 'REVIEW'
  AND lower(trim(rn.status)) IN ('pending', 'active', 'terminated', 'done')
`, reviewResult, now, requirementID, requirementID)
	if exec.Error != nil {
		return exec.Error
	}
	if !clearing && exec.RowsAffected == 0 {
		return fmt.Errorf("当前需求没有可更新的外审任务")
	}
	return nil
}
