package logic

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"
)

const (
	taskOwnerTypeMission = "mission"
)

// ensureTaskOwnerBinding 只给 mission 创建执行任务写 task_owner_bindings。
// 历史 requirement / work-item 创建路径不调用，避免改动原有写入。
func ensureTaskOwnerBinding(ctx context.Context, svcCtx *svc.ServiceContext, taskID, ownerType, ownerID string) error {
	if svcCtx == nil || svcCtx.TaskOwnerBindingModel == nil {
		return fmt.Errorf("task owner binding model not configured")
	}
	taskID = strings.TrimSpace(taskID)
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if taskID == "" || ownerType == "" || ownerID == "" {
		return nil
	}
	actorID, _ := GetUserIDFromCtx(ctx)
	return svcCtx.TaskOwnerBindingModel.EnsureOwner(ctx, taskID, ownerType, ownerID, strings.TrimSpace(actorID))
}
