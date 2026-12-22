package logic

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"
)

// Resolve generated tasks by their immutable instance rule. Manual and legacy
// tasks retain the node role; no series or current template lookup is involved.
const taskRoleIDSQL = `CASE WHEN wi.source_task_rule_key IS NOT NULL THEN
 (SELECT rule->>'roleId' FROM jsonb_array_elements(CASE WHEN jsonb_typeof(rn.default_task_rules) = 'array' THEN rn.default_task_rules ELSE '[]'::jsonb END) rule
 WHERE rule->>'ruleKey' = wi.source_task_rule_key LIMIT 1)
 ELSE rn.role_id::text END`

func (l *LifecycleAPILogic) syncRuleTasksFromMembersDelta(requirementID string, oldMembers, newMembers []types.CreateLifecycleProjectMemberRoleGroup, includeNode ...func(code, status string) bool) error {
	if l.svcCtx.DefaultDB == nil {
		return nil
	}
	var nodes []struct {
		ID                 string
		NodeCode           string
		Title              string
		Status             string
		SkipTaskGeneration bool
		DefaultTaskRules   string
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT id,node_code,title,status,skip_task_generation,default_task_rules FROM requirement_nodes WHERE requirement_id = ? AND deleted_at IS NULL AND jsonb_typeof(default_task_rules) = 'array' ORDER BY id`, requirementID).Scan(&nodes).Error; err != nil {
		return err
	}
	oldMap, newMap := membersToRoleUserMap(oldMembers), membersToRoleUserMap(newMembers)
	for _, node := range nodes {
		if len(includeNode) > 0 && !includeNode[0](node.NodeCode, node.Status) {
			continue
		}
		deletedTasks := false
		rules, err := templaterules.Parse(json.RawMessage(node.DefaultTaskRules))
		if err != nil {
			return err
		}
		for _, rule := range rules {
			var roleKey string
			if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw("SELECT role_key FROM roles WHERE id = ? AND deleted_at IS NULL", rule.RoleID).Scan(&roleKey).Error; err != nil {
				return err
			}
			if roleKey == "" {
				return fmt.Errorf("default task rule %s role is unavailable", rule.RuleKey)
			}
			roleKey = strings.ToUpper(strings.TrimSpace(roleKey))
			added, removed := diffUsers(oldMap[roleKey], newMap[roleKey])
			for _, userID := range removed {
				var items []struct {
					ID     string
					Status string
				}
				if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT id,status FROM work_items WHERE requirement_id = ? AND requirement_node_id = ? AND source_task_rule_key = ? AND assignee_user_id = ? AND work_item_type <> 'review' AND deleted_at IS NULL`, requirementID, node.ID, rule.RuleKey, userID).Scan(&items).Error; err != nil {
					return err
				}
				for _, item := range items {
					if err := l.checkRuleTaskRemoval(item.ID, item.Status); err != nil {
						return fmt.Errorf("无法移除角色 %s 的成员：%w", roleKey, err)
					}
					service := NewWorkItemService(l.ctx, l.svcCtx)
					service.afterCommit = l.afterCommit
					if strings.EqualFold(node.NodeCode, review.QualityNodeCode) {
						reviewID, err := service.softDeleteQualityReviewForSourceInTx(&model.WorkItems{Id: item.ID})
						if err != nil {
							return err
						}
						if reviewID != "" {
							l.afterCommitOrRun(func(run *LifecycleAPILogic) { DeleteQualityReviewAfterCommit(run.svcCtx, reviewID) })
						}
					}
					if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec("UPDATE work_items SET deleted_at = ?, updated_at = ? WHERE id = ?", time.Now().UTC(), time.Now().UTC(), item.ID).Error; err != nil {
						return err
					}
					deletedTasks = true
				}
			}
			if node.SkipTaskGeneration {
				continue
			}
			if isReviewTaskSubType(rule.TaskSubType) {
				var existingCount int64
				if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT COUNT(*) FROM work_items WHERE requirement_id = ? AND requirement_node_id = ? AND source_task_rule_key = ? AND work_item_type <> 'review' AND deleted_at IS NULL`, requirementID, node.ID, rule.RuleKey).Scan(&existingCount).Error; err != nil {
					return err
				}
				if existingCount > 0 {
					continue
				}
				firstUserID := strings.TrimSpace(firstNonEmpty(newMap[roleKey]...))
				if firstUserID == "" {
					continue
				}
				if err := l.insertRuleGeneratedWorkItem(requirementID, node.ID, node.NodeCode, node.Title, rule, firstUserID); err != nil {
					return err
				}
				continue
			}
			for _, userID := range added {
				if strings.TrimSpace(userID) == "" {
					continue
				}
				if err := l.insertRuleGeneratedWorkItem(requirementID, node.ID, node.NodeCode, node.Title, rule, userID); err != nil {
					return err
				}
			}
		}
		if deletedTasks {
			l.syncNodeStatusesAfterMemberTaskDeletion(requirementID, []string{node.ID})
		}
	}
	return nil
}

func isReviewTaskSubType(taskSubType string) bool {
	return strings.EqualFold(strings.TrimSpace(taskSubType), "review")
}

func (l *LifecycleAPILogic) insertRuleGeneratedWorkItem(requirementID, nodeID, nodeCode, nodeTitle string, rule templaterules.Rule, userID string) error {
	// Member linkage runs in the requirement mutation transaction. Lock the node
	// before checking so concurrent retries cannot both create the same rule task.
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec("SELECT id FROM requirement_nodes WHERE id = ? FOR UPDATE", nodeID).Error; err != nil {
		return err
	}
	existing := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("work_items").
		Where("requirement_id = ? AND requirement_node_id = ? AND source_task_rule_key = ? AND work_item_type <> 'review' AND deleted_at IS NULL", requirementID, nodeID, rule.RuleKey)
	if !isReviewTaskSubType(rule.TaskSubType) {
		existing = existing.Where("assignee_user_id = ?", userID)
	}
	var count int64
	if err := existing.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	id := uuid.NewString()
	now := time.Now().UTC()
	releaseTag := resolveWorkItemReleaseTagForAssignee(l.ctx, l.svcCtx, nodeTitle, userID)
	var releaseTagArg interface{}
	if releaseTag.Valid {
		releaseTagArg = releaseTag.String
	}
	var inserted struct{ ID string }
	result := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,title,assignee_user_id,status,extra,created_at,updated_at,task_kind,task_sub_type,source_task_rule_key,release_tag)
 VALUES(?,?,?,'requirement',?,?,'pending','{}',?,?,?,NULLIF(?,''),?,?)
 RETURNING id`, id, requirementID, nodeID, rule.Title, userID, now, now, rule.TaskKind, rule.TaskSubType, rule.RuleKey, releaseTagArg).Scan(&inserted)
	if result.Error != nil {
		return result.Error
	}
	if inserted.ID != "" {
		if err := l.associateTaskWorkflow(inserted.ID, rule); err != nil {
			return err
		}
	}
	if inserted.ID != "" && strings.EqualFold(nodeCode, review.QualityNodeCode) {
		service := NewWorkItemService(l.ctx, l.svcCtx)
		service.afterCommit = l.afterCommit
		if _, err := service.ensureQualityReviewWorkItemForSourceInTx(&model.WorkItems{Id: inserted.ID, RequirementId: requirementID, RequirementNodeId: nodeID, WorkItemType: "requirement", Title: rule.Title, AssigneeUserId: sql.NullString{String: userID, Valid: true}, SourceTaskRuleKey: sql.NullString{String: rule.RuleKey, Valid: true}, TaskKind: sql.NullString{String: rule.TaskKind, Valid: true}, TaskSubType: sql.NullString{String: rule.TaskSubType, Valid: rule.TaskSubType != ""}}); err != nil {
			return err
		}
	}
	return nil
}

func (l *LifecycleAPILogic) checkRuleTaskRemoval(id, status string) error {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "success", "done":
		return fmt.Errorf("已完成的任务不允许删除")
	}
	var count int64
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT COUNT(*) FROM task_artifacts WHERE work_item_id = ? AND artifact_type = 'FINAL' AND status = 'ACTIVE' AND deleted_at IS NULL`, id).Scan(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("该任务已有终稿产出物")
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT COUNT(*) FROM requirement_assets ra JOIN requirement_tasks rt ON rt.id=ra.requirement_task_id AND rt.deleted_at IS NULL WHERE rt.work_item_id = ? AND ra.deleted_at IS NULL`, id).Scan(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("该任务已有产出物")
	}
	return nil
}
