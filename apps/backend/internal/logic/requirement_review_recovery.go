package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// RecoverInformationReview is an Inner-only maintenance operation. No workflow
// node or work-item state is changed. PG locks serialize with terminate/restart.
func RecoverInformationReview(ctx context.Context, svcCtx *svc.ServiceContext, workItemID string) (*review.InformationRecoveryResult, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return nil, review.NewError(503, "DATABASE_UNAVAILABLE", "database unavailable", false)
	}
	var result *review.InformationRecoveryResult
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var id string
		if err := tx.Raw(`SELECT r.id FROM requirements r JOIN work_items wi ON wi.requirement_id = r.id::text WHERE wi.id = ? AND wi.deleted_at IS NULL AND r.deleted_at IS NULL FOR UPDATE OF r, wi`, workItemID).Scan(&id).Error; err != nil {
			return err
		}
		if id == "" {
			return review.NewError(404, "REVIEW_WORK_ITEM_NOT_FOUND", "review work item not found", false)
		}
		origDefaultDB := svcCtx.DefaultDB
		svcCtx.DefaultDB = tx
		defer func() {
			svcCtx.DefaultDB = origDefaultDB
		}()
		var err error
		result, err = newRequirementReviewService(svcCtx).RecoverInformationForMaintenance(ctx, workItemID)
		if err != nil {
			return err
		}
		return recordInformationRecovery(ctx, tx, id, "", "internal", result)
	})
	return result, err
}

func recordInformationRecovery(ctx context.Context, db *gorm.DB, requirementID, actorID, source string, result *review.InformationRecoveryResult) error {
	if result == nil || !result.Recovered {
		return nil
	}
	data, err := json.Marshal(map[string]any{"workItemId": result.WorkItemID, "roundId": result.RoundID, "status": result.Status, "source": source})
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Exec(`INSERT INTO audit_logs (resource_type, resource_id, action_type, actor_id, context, created_at) VALUES ('REQUIREMENT', ?, 'REQUIREMENT_INFO_REVIEW_RECOVERED', NULLIF(?, '')::uuid, ?::jsonb, ?)`, requirementID, actorID, string(data), time.Now().UTC()).Error
}

// The caller has updated (and therefore locked) the requirement in the shared
// model transaction. Finished nodes/tasks are deliberately excluded from writes.
func (l *LifecycleAPILogic) recoverInformationReviewsInTx(requirementID string) error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return review.NewError(503, "DATABASE_UNAVAILABLE", "database unavailable", false)
	}
	var rows []struct{ ID string }
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT id FROM work_items WHERE requirement_id = ? AND work_item_type = 'review' AND status = 'in_progress' AND extra #>> '{review,reviewType}' = ? AND deleted_at IS NULL FOR UPDATE`, requirementID, review.TypeRequirementInfo).Scan(&rows).Error; err != nil {
		return err
	}
	service := newRequirementReviewService(l.svcCtx)
	for _, row := range rows {
		result, err := service.RecoverInformation(l.ctx, row.ID)
		if errors.Is(err, review.ErrLegacyInformationRecovery) {
			logx.WithContext(l.ctx).Infow("[requirement-review-recovery] legacy AI review skipped during restart",
				logx.Field("requirement_id", requirementID), logx.Field("work_item_id", row.ID))
			continue
		}
		if err != nil {
			return err
		}
		if err := recordInformationRecovery(l.ctx, l.svcCtx.DefaultDB, requirementID, l.currentUserID(), "restart", result); err != nil {
			return err
		}
	}
	return nil
}

// A termination callback can run after a later restart has committed. Recheck
// under the same requirement lock so that callback cannot detach recovered data.
func supersedeReviewsIfTerminal(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string, ids []string) error {
	var cleanupErrors []error
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row struct {
			ID        string
			Status    string
			DeletedAt sql.NullTime
		}
		if err := tx.Raw(`SELECT id, status, deleted_at FROM requirements WHERE id = ? FOR UPDATE`, requirementID).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID == "" || (!row.DeletedAt.Valid && !strings.EqualFold(row.Status, "TERMINATED")) {
			return nil
		}
		service := newRequirementReviewService(svcCtx)
		for _, id := range ids {
			if err := service.Supersede(ctx, id); err != nil {
				cleanupErrors = append(cleanupErrors, fmt.Errorf("work_item_id=%s: %w", id, err))
			}
		}
		return nil
	})
	return errors.Join(append(cleanupErrors, err)...)
}
