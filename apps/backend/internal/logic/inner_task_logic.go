package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

type InnerTaskLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewInnerTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *InnerTaskLogic {
	return &InnerTaskLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *InnerTaskLogic) GetTask(taskID string) (*types.Task, error) {
	if l.svcCtx.TaskRepo == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	t, err := l.svcCtx.TaskRepo.Get(l.ctx, taskID)
	if err != nil {
		return nil, err
	}
	t.SkillDownloadURL = l.svcCtx.GetSkillDownloadURL(l.ctx, t.SkillID)
	return &t, nil
}

func (l *InnerTaskLogic) UpdateTaskStatus(taskID, status, note string) (*types.TaskStatusResponse, error) {
	if l.svcCtx.TaskRepo == nil {
		metrics.IncGatewayCallback("status", "5xx")
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	previous := l.gatewayTaskSnapshot(taskID)
	t, err := l.svcCtx.TaskRepo.UpdateStatus(l.ctx, taskID, status, note)
	if err != nil {
		metrics.IncGatewayCallback("status", gatewayCallbackErrorResult(err))
		return nil, err
	}
	metrics.IncGatewayCallback("status", metrics.GatewayStatusCallbackResult(previous.status, status))
	if err := syncCompletedTaskMemberLifecycle(l.ctx, l.svcCtx, t); err != nil {
		return nil, err
	}
	return &types.TaskStatusResponse{TaskID: t.ID, Status: t.Status}, nil
}

func (l *InnerTaskLogic) SubmitTaskResult(taskID, resultText, summary string, artifactIDs []string, metadata map[string]any) (*types.TaskResultResponse, error) {
	if l.svcCtx.TaskRepo == nil {
		metrics.IncGatewayCallback("result", "5xx")
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	artifactIDs = compactStrings(artifactIDs)
	if strings.TrimSpace(resultText) == "" && len(artifactIDs) == 0 {
		metrics.IncGatewayCallback("result", "5xx")
		return nil, fmt.Errorf("result_text is required")
	}
	if len(artifactIDs) > 0 && l.svcCtx.TaskArtifactRepo != nil {
		count, err := l.svcCtx.TaskArtifactRepo.CountActiveByTaskAndIDs(l.ctx, taskID, artifactIDs)
		if err != nil {
			metrics.IncGatewayCallback("result", "5xx")
			return nil, err
		}
		if count != len(artifactIDs) {
			metrics.IncGatewayCallback("result", "5xx")
			return nil, fmt.Errorf("artifact_ids contain artifacts outside task")
		}
	}
	previous := l.gatewayTaskSnapshot(taskID)
	t, err := l.svcCtx.TaskRepo.Complete(l.ctx, taskID, resultText, summary, artifactIDs, metadata)
	if err != nil {
		metrics.IncGatewayCallback("result", gatewayCallbackErrorResult(err))
		return nil, err
	}
	result := metrics.GatewayResultCallbackResult(previous.status)
	metrics.IncGatewayCallback("result", result)
	metrics.ObserveGatewayResultDuration(previous.createdAt, time.Now(), result)
	return &types.TaskResultResponse{TaskID: t.ID, Status: t.Status, ArtifactCount: len(artifactIDs)}, nil
}

type gatewayTaskSnapshot struct {
	status    string
	createdAt int64
}

func (l *InnerTaskLogic) gatewayTaskSnapshot(taskID string) gatewayTaskSnapshot {
	if l.svcCtx == nil || l.svcCtx.TaskRepo == nil {
		return gatewayTaskSnapshot{}
	}
	task, err := l.svcCtx.TaskRepo.Get(l.ctx, taskID)
	if err != nil {
		return gatewayTaskSnapshot{}
	}
	return gatewayTaskSnapshot{status: task.Status, createdAt: task.CreatedAt}
}

func gatewayCallbackErrorResult(err error) string {
	if errors.Is(err, repo.ErrTaskNotFound) || strings.Contains(err.Error(), "unsupported status") {
		return "4xx"
	}
	return "5xx"
}
