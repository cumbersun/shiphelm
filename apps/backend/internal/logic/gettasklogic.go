package logic

import (
	"context"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetTaskLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGetTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetTaskLogic {
	return &GetTaskLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *GetTaskLogic) GetTask(taskID string) (*types.Task, error) {
	if l.svcCtx.TaskRepo == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}

	task, err := l.svcCtx.TaskRepo.Get(l.ctx, taskID)
	if err != nil {
		return nil, err
	}

	return &task, nil
}
