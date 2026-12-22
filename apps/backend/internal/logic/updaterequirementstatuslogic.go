package logic

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

var supportedRequirementStatuses = map[string]struct{}{
	"PENDING":    {},
	"ACTIVE":     {},
	"DONE":       {},
	"TERMINATED": {},
}

type UpdateRequirementStatusLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUpdateRequirementStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UpdateRequirementStatusLogic {
	return &UpdateRequirementStatusLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *UpdateRequirementStatusLogic) UpdateRequirementStatus(requirementID string, req *types.UpdateRequirementStatusRequest) (*types.UpdateRequirementStatusResponse, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	status := strings.ToUpper(strings.TrimSpace(req.Status))
	if status == "" {
		return nil, fmt.Errorf("status must be one of PENDING ACTIVE DONE TERMINATED")
	}
	if _, ok := supportedRequirementStatuses[status]; !ok {
		return nil, fmt.Errorf("status must be one of PENDING ACTIVE DONE TERMINATED")
	}

	apiLogic := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	var out *types.UpdateRequirementStatusResponse
	if err := apiLogic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		if status == "DONE" {
			if blocked, err := hasIncompleteRequirementCompletionReview(l.ctx, tx.svcCtx, requirementID); err != nil {
				return err
			} else if blocked {
				return fmt.Errorf("需求审查尚未完成，需求不能标记为已完成")
			}
		}
		row, err := tx.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
		if err != nil {
			if err == model.ErrNotFound {
				return fmt.Errorf("requirement not found")
			}
			return err
		}
		if err := errIfRequirementNotMutable(row.Status); err != nil {
			return err
		}

		now := time.Now()
		beforeStatus := row.Status
		row.Status = status
		row.UpdatedAt = now
		switch status {
		case "DONE":
			row.CompletedAt = sql.NullTime{Time: now, Valid: true}
			row.TerminatedAt = sql.NullTime{}
		case "TERMINATED":
			row.TerminatedAt = sql.NullTime{Time: now, Valid: true}
			row.CompletedAt = sql.NullTime{}
		default:
			row.CompletedAt = sql.NullTime{}
			row.TerminatedAt = sql.NullTime{}
		}
		terminalNodes, err := tx.syncRequirementTerminalNodes(row, nil, now)
		if err != nil {
			return err
		}
		if err := tx.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
			return err
		}
		if status == "TERMINATED" {
			if err := tx.supersedeRequirementReviewsAfterCommit(requirementID); err != nil {
				return err
			}
		}
		if err := enqueueRequirementStatusActivityEvent(tx.ctx, tx.svcCtx, row, beforeStatus); err != nil {
			return err
		}
		if err := createCollaborationCompletionEventInTx(tx.ctx, tx.svcCtx.DefaultDB, tx.svcCtx, row, beforeStatus); err != nil {
			return err
		}
		if tx.svcCtx.TaskProgress != nil {
			if err := tx.svcCtx.TaskProgress.EnqueueTrigger(tx.ctx, taskprogress.TriggerInput{
				RequirementID: requirementID, TriggerType: taskprogress.TriggerRequirementFieldChanged,
				Operation: "NONE", ChangedFields: []string{"STATUS"},
			}); err != nil {
				return err
			}
		}
		if len(terminalNodes) > 0 {
			tx.publishRequirementNodesWebhookEventsAfterCommitAsync(row, terminalNodes, "node.status_changed")
		}
		tx.publishRequirementWebhookEventByIDAfterCommitAsync(row.Id, "requirement.status_changed")
		out = &types.UpdateRequirementStatusResponse{ID: row.Id, Status: row.Status}
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}
