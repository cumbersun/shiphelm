package logic

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/review"

	"github.com/zeromicro/go-zero/core/logx"
)

type collaborationParentRow struct {
	ID               string `gorm:"column:id"`
	RequirementID    string `gorm:"column:requirement_id"`
	SourceWorkItemID string `gorm:"column:source_work_item_id"`
	LeadBusinessID   string `gorm:"column:lead_business_id"`
	Status           string `gorm:"column:status"`
	ReviewType       string `gorm:"column:review_type"`
}

func (l *CollaborationAssessmentLogic) Get(workItemID string) (*review.CollaborationAssessmentViewResponse, error) {
	parent, unit, source, qualityRef, qualityStatus, err := l.loadContext(workItemID, false)
	if err != nil {
		return nil, err
	}
	if err := NewLifecycleAPILogic(l.ctx, l.svcCtx).EnsureRequirementReadable(parent.RequirementID); err != nil {
		return nil, review.NewError(403, "COLLABORATION_FORBIDDEN", "无权访问该协同确认任务", false)
	}
	if qualityStatus == review.QualityPassed && qualityRef != "" {
		qualityUnit, loadErr := review.NewQualityMongoStore(l.svcCtx.MongoDB).GetUnitByReviewWorkItem(l.ctx, qualityRef)
		if loadErr != nil {
			return nil, fmt.Errorf("load quality unit review_work_item_id=%s: %w", qualityRef, loadErr)
		}
		snapshot, ok := collaborationSnapshotFromQuality(qualityUnit)
		if !ok {
			return nil, review.NewError(409, "COLLABORATION_VERSION_STALE", "当前 PRD 快照不可用于协同确认，请刷新后重试", true)
		}
		_, activePRDErr := NewRequirementQualityReviewLogic(l.ctx, l.svcCtx).validateCurrentFinal(qualityUnit)
		needsJob := activePRDErr == nil && (unit == nil || (!l.hasActiveJob(parent.ID) && unit.Status == review.CollaborationWaitingAI))
		if needsJob {
			if enqueueErr := l.enqueue(qualityUnit, snapshot); enqueueErr != nil {
				logx.WithContext(l.ctx).Errorf("[collaboration-assessment] repair failed work_item_id=%s quality_work_item_id=%s: %+v", parent.ID, qualityRef, enqueueErr)
				return nil, fmt.Errorf("repair collaboration assessment work_item_id=%s: %w", parent.ID, enqueueErr)
			}
			unit, err = l.store.GetUnitByReviewWorkItem(l.ctx, parent.ID)
			if err != nil {
				return nil, err
			}
		}
	}
	unit, round, err := l.maybeInvalidate(unit, source.ID, qualityRef)
	if err != nil {
		return nil, err
	}
	owner := l.isSourceOwner(source)
	return l.view(parent, unit, round, qualityRef, qualityStatus, owner), nil
}

func (l *CollaborationAssessmentLogic) Confirm(workItemID string, req review.CollaborationConfirmRequest) (*review.CollaborationAssessmentViewResponse, error) {
	parent, unit, source, qualityRef, qualityStatus, err := l.loadContext(workItemID, true)
	if err != nil {
		return nil, err
	}
	current, err := l.loadCurrentSnapshot(source.ID, qualityRef)
	if err != nil {
		return nil, err
	}
	current = fillCollaborationSnapshot(unit, current)
	round, err := l.currentRound(unit)
	if err != nil {
		return nil, err
	}
	if err := review.ValidateCollaborationConfirm(unit, round, current, strings.EqualFold(source.Status, "completed"), l.isSourceOwner(source), req); err != nil {
		return nil, err
	}
	var expected *time.Time
	if round != nil && round.Confirmation != nil {
		expected = round.Confirmation.ConfirmedAt
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	unit, err = l.store.Confirm(l.ctx, unit.UnitID, unit.CycleID, round.RoundID, expected, review.CollaborationConfirmation{
		ConfirmedValues: req.Decisions,
		ConfirmedBy:     map[string]string{"userId": actorID, "userName": actorID},
	})
	if err != nil {
		return nil, err
	}
	l.syncWorkItemStatus(parent.ID, "completed")
	if err := l.projectCollaborationTags(parent.RequirementID, req.Decisions); err != nil {
		logx.WithContext(l.ctx).Errorf("[collaboration-assessment] project tags failed requirement_id=%s: %v", parent.RequirementID, err)
	}
	// 自动同步协作业务线
	l.syncBusinessLines(parent.RequirementID)
	round, _ = l.store.GetRound(l.ctx, unit.CurrentRoundID)
	owner := true
	return l.view(parent, unit, round, qualityRef, qualityStatus, owner), nil
}

func (l *CollaborationAssessmentLogic) ConfirmFailedManually(workItemID string, req review.CollaborationConfirmRequest) (*review.CollaborationAssessmentViewResponse, error) {
	parent, unit, source, qualityRef, qualityStatus, err := l.loadContext(workItemID, true)
	if err != nil {
		return nil, err
	}
	current, err := l.loadCurrentSnapshot(source.ID, qualityRef)
	if err != nil {
		return nil, err
	}
	current = fillCollaborationSnapshot(unit, current)
	if err := review.ValidateCollaborationManualConfirm(unit, current, strings.EqualFold(source.Status, "completed"), l.isSourceOwner(source), req); err != nil {
		return nil, err
	}
	if l.hasActiveJob(parent.ID) {
		return nil, review.NewError(409, "COLLABORATION_ATTEMPT_RUNNING", "协同预判重试正在执行，请完成后再确认", true)
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	unit, err = l.store.ConfirmFailedManually(l.ctx, unit, review.CollaborationConfirmation{
		ConfirmedValues: req.Decisions,
		ConfirmedBy:     map[string]string{"userId": actorID, "userName": actorID},
	})
	if err != nil {
		return nil, err
	}
	l.syncWorkItemStatus(parent.ID, "completed")
	if err := l.projectCollaborationTags(parent.RequirementID, req.Decisions); err != nil {
		logx.WithContext(l.ctx).Errorf("[collaboration-assessment] project manual tags failed requirement_id=%s: %v", parent.RequirementID, err)
	}
	l.syncBusinessLines(parent.RequirementID)
	round, err := l.store.GetRound(l.ctx, unit.CurrentRoundID)
	if err != nil {
		return nil, err
	}
	owner := true
	return l.view(parent, unit, round, qualityRef, qualityStatus, owner), nil
}

func (l *CollaborationAssessmentLogic) Retry(workItemID string, req review.CollaborationRetryRequest) (*review.CollaborationRetryResponse, error) {
	_, unit, source, qualityRef, _, err := l.loadContext(workItemID, true)
	if err != nil {
		return nil, err
	}
	current, err := l.loadCurrentSnapshot(source.ID, qualityRef)
	if err != nil {
		return nil, err
	}
	current = fillCollaborationSnapshot(unit, current)
	if err := review.ValidateCollaborationRetry(unit, current, strings.EqualFold(source.Status, "completed"), l.isSourceOwner(source), req); err != nil {
		return nil, err
	}
	if l.hasActiveJob(parentReviewWorkItemID(unit)) {
		return nil, review.NewError(409, "COLLABORATION_ATTEMPT_RUNNING", "已有生成任务正在执行", true)
	}
	qualityUnit, err := review.NewQualityMongoStore(l.svcCtx.MongoDB).GetUnitByReviewWorkItem(l.ctx, qualityRef)
	if err != nil {
		return nil, err
	}
	if qualityUnit == nil {
		return nil, review.NewError(409, "COLLABORATION_QUALITY_NOT_PASSED", "PRD 质量审查未通过", false)
	}
	if err := l.insertJob(unit.ReviewWorkItemID, unit.UnitID, qualityUnit, current.Snapshot, mustCollabPayload(qualityRef, current.Snapshot)); err != nil {
		return nil, err
	}
	l.syncWorkItemStatus(unit.ReviewWorkItemID, "in_progress")
	return &review.CollaborationRetryResponse{
		UnitID: unit.UnitID, CycleID: unit.CycleID, AttemptNo: len(unit.Attempts) + 1, Status: review.AttemptQueued,
	}, nil
}

func (l *CollaborationAssessmentLogic) GetCycle(workItemID, cycleID string) (*review.CollaborationCycleDetailResponse, error) {
	parent, unit, _, _, _, err := l.loadContext(workItemID, false)
	if err != nil {
		return nil, err
	}
	if err := NewLifecycleAPILogic(l.ctx, l.svcCtx).EnsureRequirementReadable(parent.RequirementID); err != nil {
		return nil, review.NewError(403, "COLLABORATION_FORBIDDEN", "无权访问该协同确认任务", false)
	}
	if unit == nil {
		return nil, review.NewError(404, "COLLABORATION_REVIEW_NOT_FOUND", "协同确认任务不存在", false)
	}
	rounds, err := l.store.ListRoundsByCycle(l.ctx, unit.UnitID, cycleID)
	if err != nil {
		return nil, err
	}
	attempts := []review.CollaborationAttempt{}
	for _, attempt := range unit.Attempts {
		if attempt.CycleID == cycleID {
			attempts = append(attempts, attempt)
		}
	}
	return &review.CollaborationCycleDetailResponse{CycleID: cycleID, Attempts: attempts, Rounds: rounds}, nil
}
func (l *CollaborationAssessmentLogic) projectCollaborationTags(requirementID string, values review.CollaborationDecisionValues) error {
	return (&collaborationBusiness{ctx: l.ctx, svcCtx: l.svcCtx}).writeCollaborationTags(requirementID, values, false)
}

func (l *CollaborationAssessmentLogic) loadContext(workItemID string, requireActor bool) (*collaborationParentRow, *review.CollaborationAssessmentUnit, *qualitySourceRow, string, string, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.store == nil {
		return nil, nil, nil, "", "", review.NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "协同确认存储暂不可用", true)
	}
	if requireActor {
		if _, err := GetUserIDFromCtx(l.ctx); err != nil {
			return nil, nil, nil, "", "", review.NewError(403, "COLLABORATION_FORBIDDEN", "无权访问或操作该协同确认任务", false)
		}
	}
	var parent collaborationParentRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT wi.id, wi.requirement_id, wi.source_work_item_id, wi.status,
		       COALESCE(r.lead_business_id::text, '') AS lead_business_id,
		       wi.extra #>> '{review,reviewType}' AS review_type
		FROM work_items wi
		LEFT JOIN requirements r ON r.id::text = wi.requirement_id::text AND r.deleted_at IS NULL
		WHERE wi.id::text = ?::text AND wi.work_item_type = 'review' AND wi.deleted_at IS NULL
	`, workItemID).Scan(&parent).Error; err != nil {
		return nil, nil, nil, "", "", err
	}
	if parent.ID == "" || parent.ReviewType != review.TypeRequirementCollaborationAssessment {
		return nil, nil, nil, "", "", review.NewError(404, "COLLABORATION_REVIEW_NOT_FOUND", "协同确认任务不存在", false)
	}
	source, err := l.loadSource(parent.SourceWorkItemID)
	if err != nil {
		return nil, nil, nil, "", "", err
	}
	unit, err := l.store.GetUnitByReviewWorkItem(l.ctx, parent.ID)
	if err != nil {
		return nil, nil, nil, "", "", err
	}
	qualityID := l.findQualityWorkItemID(parent.SourceWorkItemID)
	qualityStatus := ""
	if qualityID != "" {
		if qualityUnit, qerr := review.NewQualityMongoStore(l.svcCtx.MongoDB).GetUnitByReviewWorkItem(l.ctx, qualityID); qerr == nil && qualityUnit != nil {
			qualityStatus = qualityUnit.Status
		}
	}
	return &parent, unit, source, qualityID, qualityStatus, nil
}

func (l *CollaborationAssessmentLogic) loadSource(sourceWorkItemID string) (*qualitySourceRow, error) {
	var source qualitySourceRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id, title, COALESCE(assignee_user_id::text, '') assignee_user_id, status, completed_at
		FROM work_items WHERE id = ? AND deleted_at IS NULL AND work_item_type <> 'review'
	`, sourceWorkItemID).Scan(&source).Error; err != nil {
		return nil, err
	}
	if source.ID == "" {
		return nil, review.NewError(409, "COLLABORATION_SOURCE_NOT_COMPLETED", "来源任务不存在", false)
	}
	return &source, nil
}

func (l *CollaborationAssessmentLogic) findQualityWorkItemID(sourceWorkItemID string) string {
	var id string
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id FROM work_items
		WHERE source_work_item_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		  AND extra #>> '{review,reviewType}' = ?
		LIMIT 1
	`, sourceWorkItemID, review.TypeRequirementQuality).Scan(&id)
	return strings.TrimSpace(id)
}

func (l *CollaborationAssessmentLogic) loadCurrentSnapshot(sourceWorkItemID, qualityWorkItemID string) (review.CollaborationCurrentView, error) {
	return l.currentView(qualityWorkItemID, review.CollaborationSourceSnapshot{})(l.ctx, sourceWorkItemID)
}

func (l *CollaborationAssessmentLogic) maybeInvalidate(unit *review.CollaborationAssessmentUnit, sourceWorkItemID, qualityWorkItemID string) (*review.CollaborationAssessmentUnit, *review.CollaborationAssessmentRound, error) {
	if unit == nil {
		return nil, nil, nil
	}
	current, err := l.loadCurrentSnapshot(sourceWorkItemID, qualityWorkItemID)
	current = fillCollaborationSnapshot(unit, current)
	if err == nil && !current.QualityPassed && unit.Status != review.CollaborationInvalidated && unit.Status != review.CollaborationDeleted {
		unit, err = l.store.Invalidate(l.ctx, unit.UnitID)
		if err != nil {
			return nil, nil, err
		}
		l.syncWorkItemStatus(unit.ReviewWorkItemID, "pending")
		return unit, nil, nil
	}
	if err == nil && current.Snapshot.ArtifactID != "" && review.ShouldInvalidateCollaborationUnit(unit, current.Snapshot) {
		unit, err = l.store.Invalidate(l.ctx, unit.UnitID)
		if err != nil {
			return nil, nil, err
		}
		l.syncWorkItemStatus(unit.ReviewWorkItemID, "pending")
		return unit, nil, nil
	}
	round, err := l.currentRound(unit)
	return unit, round, err
}

func (l *CollaborationAssessmentLogic) currentRound(unit *review.CollaborationAssessmentUnit) (*review.CollaborationAssessmentRound, error) {
	if unit == nil || strings.TrimSpace(unit.CurrentRoundID) == "" {
		return nil, nil
	}
	return l.store.GetRound(l.ctx, unit.CurrentRoundID)
}

func (l *CollaborationAssessmentLogic) isSourceOwner(source *qualitySourceRow) bool {
	if source == nil {
		return false
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	return err == nil && actorID != "" && actorID == source.AssigneeID
}

func (l *CollaborationAssessmentLogic) view(parent *collaborationParentRow, unit *review.CollaborationAssessmentUnit, round *review.CollaborationAssessmentRound, qualityID, qualityStatus string, owner bool) *review.CollaborationAssessmentViewResponse {
	ownerCopy := owner
	view := review.BuildCollaborationCurrentView(parent.ID, parent.RequirementID, qualityID, qualityStatus, unit, round, &ownerCopy)
	if view.Permissions.CanManualConfirm && l.hasActiveJob(parent.ID) {
		view.Permissions.CanManualConfirm = false
	}
	policy := l.svcCtx.Conf().RequirementInteractionPolicy
	controlledID := policy.NormalizedControlledBusinessLineID()
	isControlled := controlledID == "" || strings.TrimSpace(parent.LeadBusinessID) == controlledID
	view.InteractionPolicy = review.RequirementInteractionPolicyView{IsControlledBusinessLine: isControlled}
	if !isControlled {
		view.InteractionPolicy.DisabledTagCodes = append([]string(nil), policy.RestrictedTagCodes...)
		view.InteractionPolicy.HiddenDecisionCodes = []string{review.CollaborationFieldGatepay}
	}
	// Current business values may change after confirmation. Never overwrite the
	// immutable confirmation response with the live tag projection.
	if view.Confirmation != nil && view.Decisions != nil {
		l.syncViewDecisionsFromRequirementTags(parent.RequirementID, view.Decisions)
	}
	return &view
}

func (l *CollaborationAssessmentLogic) syncViewDecisionsFromRequirementTags(requirementID string, decisions *review.CollaborationAIDecisions) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementTagRepo == nil || decisions == nil {
		return
	}
	current, err := (&collaborationBusiness{ctx: l.ctx, svcCtx: l.svcCtx}).read(requirementID)
	if err == nil {
		*decisions = current
	}
}

func (l *CollaborationAssessmentLogic) syncWorkItemStatus(workItemID, status string) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || strings.TrimSpace(workItemID) == "" {
		return
	}
	now := time.Now().UTC()
	completedAt := interface{}(nil)
	if status == "completed" {
		completedAt = now
	}
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE work_items
		SET status = ?, completed_at = ?, updated_at = ?
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, status, completedAt, now, workItemID).Error
}

func (l *CollaborationAssessmentLogic) hasActiveJob(reviewWorkItemID string) bool {
	var id string
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id::text FROM collaboration_assessment_jobs
		WHERE review_work_item_id = ? AND status IN ('pending', 'processing')
		LIMIT 1
	`, reviewWorkItemID).Scan(&id)
	return strings.TrimSpace(id) != ""
}

func parentReviewWorkItemID(unit *review.CollaborationAssessmentUnit) string {
	if unit == nil {
		return ""
	}
	return unit.ReviewWorkItemID
}

func fillCollaborationSnapshot(unit *review.CollaborationAssessmentUnit, current review.CollaborationCurrentView) review.CollaborationCurrentView {
	if unit == nil {
		return current
	}
	if current.Snapshot.ContentHash == "" && current.Snapshot.ArtifactID == unit.SourceArtifact.ArtifactID {
		current.Snapshot.ContentHash = unit.SourceArtifact.ContentHash
	}
	if current.Snapshot.CompletionVersion == "" {
		current.Snapshot.CompletionVersion = unit.SourceCompletionVersion
	}
	return current
}

func mustCollabPayload(qualityWorkItemID string, snapshot review.CollaborationSourceSnapshot) []byte {
	payload, _ := json.Marshal(collaborationJobPayload{
		QualityWorkItemID: qualityWorkItemID, ArtifactID: snapshot.ArtifactID, Title: snapshot.Title, Format: snapshot.Format,
	})
	return payload
}

// syncBusinessLines 协同确认后按当前标签映射全量刷新协作业务线，失败只打日志不中断主流程。
func (l *CollaborationAssessmentLogic) syncBusinessLines(requirementID string) {
	if l.svcCtx == nil || l.svcCtx.RequirementTagRepo == nil || l.svcCtx.TagBusinessMappingModel == nil || l.svcCtx.BusinessLinkRepo == nil {
		return
	}
	if err := (&collaborationBusiness{ctx: l.ctx, svcCtx: l.svcCtx}).syncBusinessLines(requirementID); err != nil {
		LogSyncError(requirementID, "collab-sync", err)
	}
}
