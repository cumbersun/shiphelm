package logic

import (
	"context"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// syncCompletedTaskMemberLifecycle keeps the legacy node-member completion path
// for tasks that are not backed by work_items. Work item completion must remain
// an explicit PATCH /api/work-items/:id status change.
func syncCompletedTaskMemberLifecycle(ctx context.Context, svcCtx *svc.ServiceContext, task types.Task) error {
	taskRow, err := completedTaskLifecycleRow(ctx, svcCtx, task)
	if err != nil || taskRow == nil {
		return err
	}
	if strings.TrimSpace(nullableStringOrEmpty(taskRow.WorkItemId)) != "" {
		return nil
	}
	return syncCompletedTaskToNodeMember(ctx, svcCtx, taskRow)
}

func completedTaskLifecycleRow(ctx context.Context, svcCtx *svc.ServiceContext, task types.Task) (*model.RequirementTasks, error) {
	if !taskCompletionShouldSyncLifecycle(task.Status) || svcCtx == nil || svcCtx.RequirementTasksModel == nil {
		return nil, nil
	}
	taskID := strings.TrimSpace(task.ID)
	if taskID == "" {
		return nil, nil
	}
	taskRow, err := svcCtx.RequirementTasksModel.FindOne(ctx, taskID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	if strings.TrimSpace(nullableStringOrEmpty(taskRow.RequirementNodeId)) == "" || strings.TrimSpace(nullableStringOrEmpty(taskRow.RequirementId)) == "" {
		return nil, nil
	}
	return taskRow, nil
}

func taskCompletionShouldSyncLifecycle(status string) bool {
	switch strings.TrimSpace(status) {
	case "completed", "success", "done":
		return true
	default:
		return false
	}
}

func syncCompletedTaskToNodeMember(ctx context.Context, svcCtx *svc.ServiceContext, taskRow *model.RequirementTasks) error {
	actorID := strings.TrimSpace(nullableStringOrEmpty(taskRow.AssigneeUserId))
	if actorID == "" || svcCtx.RequirementNodesModel == nil {
		return nil
	}
	requirementID := strings.TrimSpace(nullableStringOrEmpty(taskRow.RequirementId))
	nodeID := strings.TrimSpace(nullableStringOrEmpty(taskRow.RequirementNodeId))
	node, err := svcCtx.RequirementNodesModel.FindOne(ctx, nodeID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil
		}
		return err
	}
	if node.DeletedAt.Valid {
		return nil
	}
	lifecycle := NewLifecycleAPILogic(ctx, svcCtx)
	cardID := strings.TrimSpace(node.NodeCode)
	if cardID == "" {
		return nil
	}
	if err := lifecycle.syncNodeMembersFromSchedules(requirementID, node, schedulesFromNode(node)); err != nil {
		return err
	}
	now := taskCompletionTime(taskRow)
	if svcCtx.DefaultDB != nil {
		err = svcCtx.DefaultDB.Table("requirement_node_members").
			Where("requirement_node_id = ? and user_id = ? and deleted_at is null", node.Id, actorID).
			Updates(map[string]any{"part_status": "completed", "completed_at": now, "completed_by_user_id": actorID, "updated_at": now}).Error
		if err != nil {
			return err
		}
	}
	_, err = lifecycle.autoCompleteRequirementCardWhenAllPartsDone(requirementID, cardID, node, actorID, now)
	return err
}

func taskCompletionTime(taskRow *model.RequirementTasks) time.Time {
	if taskRow != nil && taskRow.FinishedAt.Valid {
		return taskRow.FinishedAt.Time.UTC()
	}
	return time.Now().UTC()
}
