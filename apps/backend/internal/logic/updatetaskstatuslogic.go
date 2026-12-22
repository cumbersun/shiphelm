package logic

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type UpdateTaskStatusLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateTaskStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateTaskStatusLogic {
	ctx = bindActivityOperation(ctx)
	return &UpdateTaskStatusLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateTaskStatusLogic) UpdateTaskStatus(taskID string, req *types.UpdateTaskStatusRequest) (*types.TaskStatusResponse, error) {
	if l.svcCtx.TaskRepo == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}

	statusInput := strings.TrimSpace(req.Status)
	if statusInput == "" {
		return nil, fmt.Errorf("status is required")
	}

	status, ok := repo.NormalizeExternalTaskStatus(statusInput)
	if !ok {
		return nil, fmt.Errorf("unsupported status: %s", statusInput)
	}

	task, err := l.svcCtx.TaskRepo.UpdateStatus(l.ctx, taskID, status, req.Note)
	if err != nil {
		return nil, err
	}
	if err := syncCompletedTaskMemberLifecycle(l.ctx, l.svcCtx, task); err != nil {
		return nil, err
	}
	if workItemID := strings.TrimSpace(task.WorkItemID); workItemID != "" {
		alreadyStarted := false
		if l.svcCtx.WorkItemsModel != nil {
			if wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID); err == nil && wi != nil {
				alreadyStarted = wi.StartedAt.Valid
			}
		}
		if err := enqueueTaskStartedActivityEvent(l.ctx, l.svcCtx, workItemID, "", task.Status, alreadyStarted); err != nil {
			return nil, err
		}
	}

	return &types.TaskStatusResponse{
		TaskID: task.ID,
		Status: task.Status,
	}, nil
}
