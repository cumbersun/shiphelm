package logic

import (
	"context"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type ListTasksByWorkItemLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewListTasksByWorkItemLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ListTasksByWorkItemLogic {
	return &ListTasksByWorkItemLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *ListTasksByWorkItemLogic) ListTasksByWorkItem(workItemID string) ([]types.TaskSummary, error) {
	if l.svcCtx.RequirementTasksModel == nil {
		return nil, nil
	}

	tasks, err := l.svcCtx.RequirementTasksModel.FindByWorkItemID(l.ctx, workItemID)
	if err != nil {
		return nil, err
	}

	result := make([]types.TaskSummary, 0, len(tasks))
	for _, t := range tasks {
		summary := types.TaskSummary{
			ID:        t.Id,
			TaskNo:    t.TaskNo,
			Status:    t.Status,
			CreatedAt: t.CreatedAt.Unix(),
			UpdatedAt: t.UpdatedAt.Unix(),
		}
		if t.ResultSummary != "" && t.ResultSummary != "{}" {
			summary.ResultSummary = t.ResultSummary
		}
		if t.WorkItemId.Valid {
			summary.WorkItemID = t.WorkItemId.String
		}
		if t.ExternalRunId.Valid {
			summary.ExternalRunID = t.ExternalRunId.String
		}
		if t.StartedAt.Valid {
			summary.StartedAt = t.StartedAt.Time.Unix()
		}
		if t.FinishedAt.Valid {
			summary.FinishedAt = t.FinishedAt.Time.Unix()
		}
		if t.ErrorMessage.Valid {
			summary.ErrorMessage = t.ErrorMessage.String
		}
		result = append(result, summary)
	}

	return result, nil
}
