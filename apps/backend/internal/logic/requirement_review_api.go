package logic

import (
	"context"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// RequirementReviewLogic is the HTTP-facing application layer. The review
// package owns AI/Mongo behavior; this layer owns platform authorization and
// lifecycle projection updates.
type reviewFinalizerOutcome struct {
	requirementID  string
	previousStatus string
	completed      bool
}

type RequirementReviewLogic struct {
	ctx                  context.Context
	svcCtx               *svc.ServiceContext
	svc                  *review.Service
	lastFinalizerOutcome reviewFinalizerOutcome
}

// GetRequirementReviewWorkItem is the information-review-only detail seam.
// Quality review tasks use /api/quality-review-work-items/:workItemId.
func GetRequirementReviewWorkItem(ctx context.Context, svcCtx *svc.ServiceContext, workItemID string) (*review.CurrentReviewResponse, error) {
	return NewRequirementReviewLogic(ctx, svcCtx).Get(workItemID)
}

func NewRequirementReviewLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RequirementReviewLogic {
	service := newRequirementReviewService(svcCtx)
	logic := &RequirementReviewLogic{ctx: ctx, svcCtx: svcCtx, svc: service}
	service.SetConfirmationWriter(logic.writeRequirementInfoInTx)
	service.SetConfirmationFinalizer(logic.finalizeRequirementAfterReviewInTx)
	return logic
}

func (l *RequirementReviewLogic) Get(workItemID string) (*review.CurrentReviewResponse, error) {
	_, _, canWrite, err := l.authorize(workItemID, false)
	if err != nil {
		return nil, err
	}
	value, err := l.svc.GetCurrent(l.ctx, workItemID, canWrite, canWrite)
	return review.ToCurrentReviewResponse(value), err
}

func (l *RequirementReviewLogic) Retry(workItemID, roundID string) (*review.ReviewRoundResponse, error) {
	actorID, _, _, err := l.authorize(workItemID, true)
	if err != nil {
		return nil, err
	}
	value, err := l.svc.Retry(l.ctx, workItemID, roundID, actorID)
	return review.ToReviewRoundResponse(value), err
}

func (l *RequirementReviewLogic) Confirm(workItemID, roundID string, values review.RequirementInfoValues, expectedContent *review.RequirementInfoContent, expectedSites *[]string, expectedInfoFields ...*review.RequirementInfoFields) (*review.ReviewConfirmationResponse, error) {
	actorID, actorName, _, err := l.authorize(workItemID, true)
	if err != nil {
		return nil, err
	}
	var requirementID string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT requirement_id FROM work_items WHERE id = ? AND deleted_at IS NULL
	`, workItemID).Scan(&requirementID).Error; err != nil {
		return nil, err
	}
	beforeStatus := ""
	if requirementID != "" {
		statuses, statusErr := loadEffectiveRequirementStatuses(l.ctx, l.svcCtx, []string{requirementID})
		if statusErr != nil {
			return nil, statusErr
		}
		beforeStatus = statuses[requirementID]
	}
	l.lastFinalizerOutcome = reviewFinalizerOutcome{}
	confirmation, err := l.svc.Confirm(l.ctx, workItemID, roundID, actorID, actorName, values, expectedContent, expectedSites, expectedInfoFields...)
	if err != nil {
		return nil, err
	}
	if requirementID != "" {
		if err := l.advanceLifecycleProjectionWithReviewGateFromBefore(requirementID, workItemID, actorID, beforeStatus); err != nil {
			return nil, err
		}
		if err := l.finalizePostConfirmCompletion(requirementID, beforeStatus, actorID); err != nil {
			return nil, err
		}
	}
	return review.ToReviewConfirmationResponse(confirmation), nil
}

func (l *RequirementReviewLogic) finalizePostConfirmCompletion(requirementID, beforeStatus, actorID string) error {
	api := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	row, extra, err := api.loadRequirementRow(requirementID)
	if err != nil {
		return err
	}
	outcome := l.lastFinalizerOutcome
	l.lastFinalizerOutcome = reviewFinalizerOutcome{}
	if outcome.completed && outcome.requirementID == requirementID {
		// finalizeRequirementAfterReviewInTx already transitioned requirements.status
		// to DONE atomically inside the review confirmation transaction. Emit the
		// completion side-effect events once without re-running auto-complete.
		if err := api.emitRequirementCompletionEvents(requirementID, row, outcome.previousStatus, beforeStatus, actorID); err != nil {
			logx.WithContext(l.ctx).Errorf("finalizeRequirementAfterReviewInTx completion events: %v", err)
		}
		return nil
	}
	api.autoCompleteRequirementWhenAllCardsDone(requirementID, row, extra, beforeStatus, actorID)
	return nil
}

func (l *RequirementReviewLogic) ListRounds(workItemID string, offset, limit int) (*review.ReviewRoundListResponse, error) {
	if _, _, _, err := l.authorize(workItemID, false); err != nil {
		return nil, err
	}
	value, err := l.svc.ListRounds(l.ctx, workItemID, offset, limit)
	return review.ToReviewRoundListResponse(value), err
}

func (l *RequirementReviewLogic) GetRound(workItemID, roundID string) (*review.ReviewRoundResponse, error) {
	if _, _, _, err := l.authorize(workItemID, false); err != nil {
		return nil, err
	}
	value, err := l.svc.GetRound(l.ctx, workItemID, roundID)
	return review.ToReviewRoundResponse(value), err
}

func (l *RequirementReviewLogic) authorize(workItemID string, write bool) (string, string, bool, error) {
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return "", "", false, err
	}
	var item struct {
		RequirementID string `gorm:"column:requirement_id"`
		AssigneeID    string `gorm:"column:assignee_user_id"`
		ReviewType    string `gorm:"column:review_type"`
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", "", false, review.NewError(503, "DATABASE_UNAVAILABLE", "database is unavailable", false)
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT requirement_id, COALESCE(assignee_user_id::text, '') AS assignee_user_id,
		       extra #>> '{review,reviewType}' AS review_type
		FROM work_items
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, workItemID).Scan(&item).Error; err != nil {
		return "", "", false, err
	}
	if item.RequirementID == "" {
		return "", "", false, review.NewError(404, "REVIEW_WORK_ITEM_NOT_FOUND", "review work item not found", false)
	}
	if item.ReviewType != review.TypeRequirementInfo {
		return "", "", false, review.NewError(409, "REVIEW_TYPE_MISMATCH", "this endpoint only supports information review work items", false)
	}
	api := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	isAssignee := strings.TrimSpace(item.AssigneeID) == actorID
	isAdministrator := IsAdminFromCtx(l.ctx) || IsSpaceAdminFromCtx(l.ctx)
	if err := api.EnsureRequirementReadable(item.RequirementID); err != nil && !isAssignee && !isAdministrator {
		return "", "", false, review.NewError(403, "REVIEW_FORBIDDEN", "you cannot access this review task", false)
	}
	canWrite := isAdministrator || isAssignee
	if !canWrite {
		canWrite = api.EnsureRequirementModifiable(item.RequirementID) == nil
	}
	if write && !canWrite {
		return "", "", false, review.NewError(403, "REVIEW_FORBIDDEN", "you cannot operate this review task", false)
	}
	actorName := ""
	if l.svcCtx.UsersModel != nil {
		if user, findErr := l.svcCtx.UsersModel.FindOne(l.ctx, actorID); findErr == nil {
			actorName = user.Username
		}
	}
	return actorID, actorName, canWrite, nil
}

func (l *RequirementReviewLogic) advanceLifecycleProjection(requirementID string) error {
	api := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	row, extra, err := api.loadRequirementRow(requirementID)
	if err != nil {
		return err
	}
	row.CurrentPhaseCode = api.currentPhaseCodeForRequirement(row, extra.Cards)
	row.UpdatedAt = time.Now().UTC()
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return err
	}
	refreshCurrentVisibleNode(l.ctx, l.svcCtx, requirementID)
	return nil
}

// advanceLifecycleProjectionWithReviewGate 与 advanceLifecycleProjection 等价，
// 但额外读取需求状态前后快照、按 "信息审查 + 质量审查" 组合边沿触发活动事件。
// 锁通过 FOR UPDATE 单行锁与 release 顺序锁避免并发；事件按"本轮转换"由 outbox 去重
// （转换身份取评审工项锚点节点本轮的完成版本，回滚后重新完成可以再发一条）。
func (l *RequirementReviewLogic) advanceLifecycleProjectionWithReviewGate(requirementID, reviewWorkItemID, actorID string) error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return l.advanceLifecycleProjection(requirementID)
	}
	ctx := l.ctx
	before, err := loadEffectiveRequirementStatuses(ctx, l.svcCtx, []string{requirementID})
	if err != nil {
		return err
	}
	return l.advanceLifecycleProjectionWithReviewGateFromBefore(requirementID, reviewWorkItemID, actorID, before[requirementID])
}

func (l *RequirementReviewLogic) advanceLifecycleProjectionWithReviewGateFromBefore(requirementID, reviewWorkItemID, actorID, beforeStatus string) error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return l.advanceLifecycleProjection(requirementID)
	}
	ctx := l.ctx
	var lockedID string
	if err := l.svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT id FROM requirements WHERE id = ? AND deleted_at IS NULL FOR UPDATE
	`, requirementID).Scan(&lockedID).Error; err != nil {
		return err
	}
	if strings.TrimSpace(beforeStatus) == "" {
		before, err := loadEffectiveRequirementStatuses(ctx, l.svcCtx, []string{requirementID})
		if err != nil {
			return err
		}
		beforeStatus = before[requirementID]
	}
	// 2. 推进 lifecycle + 刷新可见节点。
	if err := l.advanceLifecycleProjection(requirementID); err != nil {
		return err
	}
	// 3. 重新读取需求状态后置快照。
	after, err := loadEffectiveRequirementStatuses(ctx, l.svcCtx, []string{requirementID})
	if err != nil {
		return err
	}
	if blocked, err := hasIncompleteRequirementCompletionReview(ctx, l.svcCtx, requirementID); err != nil {
		return err
	} else if blocked {
		return nil
	}
	// 4. 边沿触发：仅在 before="设计中" 且 after≠"设计中" 且 after≠"已完成" 时发事件。
	occurredAt := time.Now().UTC()
	transitionKey := loadRequirementReviewGateTransitionKey(ctx, l.svcCtx.DefaultDB, reviewWorkItemID, occurredAt)
	return enqueueRequirementReviewGateStatusEvent(ctx, l.svcCtx, requirementID, transitionKey, beforeStatus, after[requirementID], occurredAt, actorID)
}

func (l *RequirementReviewLogic) finalizeRequirementAfterReviewInTx(ctx context.Context, tx *gorm.DB, requirementID string, confirmedAt time.Time, actorID string) error {
	l.lastFinalizerOutcome = reviewFinalizerOutcome{}
	var requirement struct {
		Status string `gorm:"column:status"`
		Extra  string `gorm:"column:extra"`
	}
	if err := tx.WithContext(ctx).Raw(`
		SELECT status, extra::text AS extra
		FROM requirements
		WHERE id = ? AND deleted_at IS NULL
		FOR UPDATE
	`, requirementID).Scan(&requirement).Error; err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(requirement.Status), "TERMINATED") {
		return review.NewError(409, "REQUIREMENT_TERMINATED", "terminated requirement cannot be completed", false)
	}
	if strings.EqualFold(strings.TrimSpace(requirement.Status), "DONE") {
		return nil
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(requirement.Extra, &extra); err != nil {
		return err
	}
	enabledRoles := make(map[string]struct{})
	for _, roleKey := range extra.EnabledRoleKeys {
		if key := strings.ToUpper(strings.TrimSpace(roleKey)); key != "" {
			enabledRoles[key] = struct{}{}
		}
	}
	if len(enabledRoles) == 0 {
		for _, member := range extra.Members {
			if key := strings.ToUpper(strings.TrimSpace(member.RoleKey)); key != "" {
				enabledRoles[key] = struct{}{}
			}
		}
	}
	if len(enabledRoles) == 0 {
		return nil
	}
	var nodes []struct {
		Status  string `gorm:"column:status"`
		RoleKey string `gorm:"column:role_key"`
	}
	if err := tx.WithContext(ctx).Raw(`
		SELECT rn.status, r.role_key
		FROM requirement_nodes rn
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL
	`, requirementID).Scan(&nodes).Error; err != nil {
		return err
	}
	anyVisible := false
	for _, node := range nodes {
		if _, ok := enabledRoles[strings.ToUpper(strings.TrimSpace(node.RoleKey))]; !ok {
			continue
		}
		anyVisible = true
		status := strings.ToLower(strings.TrimSpace(node.Status))
		if status != "done" && status != "completed" && status != "skipped" {
			return nil
		}
	}
	if !anyVisible {
		return nil
	}
	var incompleteQualityReviews int64
	if err := tx.WithContext(ctx).Raw(`
		SELECT COUNT(*)
		FROM work_items
		WHERE requirement_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		  AND status <> 'completed'
		  AND extra #>> '{review,reviewType}' = ?
	`, requirementID, review.TypeRequirementQuality).Scan(&incompleteQualityReviews).Error; err != nil {
		return err
	}
	if incompleteQualityReviews > 0 {
		return nil
	}
	updatedBy := ""
	if isRequirementUserUUID(actorID) {
		updatedBy = strings.TrimSpace(actorID)
	}
	if err := tx.WithContext(ctx).Exec(`
		UPDATE requirements
		SET status = 'DONE',
		    completed_at = COALESCE(completed_at, ?),
		    terminated_at = NULL,
		    updated_at = ?,
		    updated_by = NULLIF(?, '')::uuid
		WHERE id = ? AND deleted_at IS NULL
	`, confirmedAt, confirmedAt, updatedBy, requirementID).Error; err != nil {
		return err
	}
	l.lastFinalizerOutcome = reviewFinalizerOutcome{
		requirementID:  requirementID,
		previousStatus: strings.TrimSpace(requirement.Status),
		completed:      true,
	}
	return nil
}

func ReviewErrorDetails(err error) (int, string, string, bool) {
	if typed, ok := review.IsReviewError(err); ok {
		return typed.HTTPStatus, typed.Code, review.UserFacingMessage(typed.Code, typed.Message), typed.Retryable
	}
	if errors.Is(err, model.ErrNotFound) {
		return 404, "NOT_FOUND", review.UserFacingMessage("NOT_FOUND", ""), false
	}
	logx.Errorf("[requirement-review] unexpected error: %+v", err)
	return 500, "INTERNAL_ERROR", review.UserFacingMessage("INTERNAL_ERROR", ""), false
}
