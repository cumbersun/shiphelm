package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

type collaborationAssessmentNotificationClaim struct {
	ID string `gorm:"column:id"`
}

func claimCollaborationAssessmentNotification(ctx context.Context, db *gorm.DB, unitID, cycleID, roundID, recipientUserID, receiveID, receiveIDType string, payload []byte) (string, error) {
	if db == nil || strings.TrimSpace(unitID) == "" || strings.TrimSpace(cycleID) == "" || strings.TrimSpace(roundID) == "" || strings.TrimSpace(recipientUserID) == "" {
		return "", nil
	}
	var claim collaborationAssessmentNotificationClaim
	result := db.WithContext(ctx).Raw(`
        INSERT INTO collaboration_assessment_notification_tasks
            (unit_id, cycle_id, round_id, recipient_user_id, recipient_receive_id, recipient_receive_id_type, message_payload)
        VALUES (?, ?, ?, ?, ?, ?, ?::jsonb)
        ON CONFLICT (unit_id, cycle_id, round_id, recipient_user_id) DO NOTHING
        RETURNING id`, unitID, cycleID, roundID, recipientUserID, receiveID, receiveIDType, string(payload)).Scan(&claim)
	if result.Error != nil {
		return "", result.Error
	}
	return strings.TrimSpace(claim.ID), nil
}

func finishCollaborationAssessmentNotification(ctx context.Context, db *gorm.DB, claimID string, sendErr error) {
	if db == nil || strings.TrimSpace(claimID) == "" {
		return
	}
	status := "sent"
	lastError := ""
	var sentAt any = time.Now().UTC()
	if sendErr != nil {
		status = "failed"
		lastError = sendErr.Error()
		sentAt = nil
	}
	if err := db.WithContext(ctx).Exec(`UPDATE collaboration_assessment_notification_tasks SET status = ?, sent_at = ?, last_error = ?, updated_at = NOW() WHERE id = ?`, status, sentAt, lastError, claimID).Error; err != nil {
		logx.WithContext(ctx).Errorf("[collaboration-assessment] update notification claim id=%s: %v", claimID, err)
	}
}

type collaborationJobPayload struct {
	QualityWorkItemID string `json:"qualityWorkItemId"`
	ArtifactID        string `json:"artifactId"`
	Title             string `json:"title"`
	Format            string `json:"format"`
}

func enqueueCollaborationAssessmentAfterQualityPassed(ctx context.Context, svcCtx *svc.ServiceContext, unit *review.QualityReviewUnit) {
	if svcCtx == nil || unit == nil || !review.ShouldEnqueueCollaborationAssessment(unit.Status, true) {
		return
	}
	snapshot, ok := collaborationSnapshotFromQuality(unit)
	if !ok {
		return
	}
	if _, err := NewRequirementQualityReviewLogic(ctx, svcCtx).validateCurrentFinal(unit); err != nil {
		logx.WithContext(ctx).Errorf("[collaboration-assessment] selected PRD is no longer active source=%s err=%v", unit.SourceWorkItemID, err)
		return
	}
	if err := NewCollaborationAssessmentLogic(ctx, svcCtx).enqueue(unit, snapshot); err != nil {
		logx.WithContext(ctx).Errorf("[collaboration-assessment] enqueue after quality passed source=%s err=%v", unit.SourceWorkItemID, err)
		return
	}
	go processCollaborationAssessmentJobs(context.Background(), svcCtx, 1)
}

func collaborationSnapshotFromQuality(unit *review.QualityReviewUnit) (review.CollaborationSourceSnapshot, bool) {
	if unit == nil {
		return review.CollaborationSourceSnapshot{}, false
	}
	artifact := unit.WorkingArtifact
	if artifact == nil {
		artifact = unit.SourceArtifact
	}
	if artifact == nil || strings.TrimSpace(artifact.ArtifactID) == "" || strings.TrimSpace(artifact.Checksum) == "" || strings.TrimSpace(artifact.ContentHash) == "" {
		return review.CollaborationSourceSnapshot{}, false
	}
	format := strings.ToLower(strings.TrimSpace(artifact.Format))
	if format != "md" && format != "markdown" {
		return review.CollaborationSourceSnapshot{}, false
	}
	return review.CollaborationSourceSnapshot{
		ArtifactID:        artifact.ArtifactID,
		Checksum:          artifact.Checksum,
		ContentHash:       artifact.ContentHash,
		CompletionVersion: unit.SourceCompletionVersion,
		Format:            "md",
		Title:             artifact.FileName,
	}, true
}

type CollaborationAssessmentLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	store  *review.CollaborationMongoStore
	client *review.LimenClient
}

func NewCollaborationAssessmentLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CollaborationAssessmentLogic {
	logic := &CollaborationAssessmentLogic{ctx: ctx, svcCtx: svcCtx}
	if svcCtx == nil {
		return logic
	}
	logic.store = review.NewCollaborationMongoStore(svcCtx.MongoDB)
	conf := svcCtx.Conf().RequirementReviewAI
	timeoutSeconds := conf.QualityTimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 600
	}
	logic.client = review.NewLimenClient(review.LimenConfig{
		BaseURL: conf.BaseURL, AssistantID: conf.AssistantID, ModelName: conf.ModelName, Token: conf.LimenToken,
		GateUserID: conf.GateUserID, TimeoutSeconds: timeoutSeconds, DebugLogPayloads: conf.DebugLogPayloads,
	})
	return logic
}

func (l *CollaborationAssessmentLogic) enqueue(qualityUnit *review.QualityReviewUnit, snapshot review.CollaborationSourceSnapshot) error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.store == nil || qualityUnit == nil {
		return review.NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	reviewWorkItem, err := l.upsertWorkItem(qualityUnit)
	if err != nil {
		return fmt.Errorf("ensure collaboration work item: %w", err)
	}
	unit, err := l.store.EnsureUnit(l.ctx, review.CollaborationAssessmentUnit{
		RequirementID: qualityUnit.RequirementID, SourceWorkItemID: qualityUnit.SourceWorkItemID,
		ReviewWorkItemID: reviewWorkItem.Id, Status: review.CollaborationWaitingAI,
	})
	if err != nil {
		return fmt.Errorf("ensure collaboration mongo unit review_work_item_id=%s: %w", reviewWorkItem.Id, err)
	}
	if collaborationAssessmentAlreadyHandled(unit, snapshot) {
		return nil
	}
	payload, err := json.Marshal(collaborationJobPayload{QualityWorkItemID: qualityUnit.ReviewWorkItemID, ArtifactID: snapshot.ArtifactID, Title: snapshot.Title, Format: snapshot.Format})
	if err != nil {
		return fmt.Errorf("marshal collaboration job payload: %w", err)
	}
	if err := l.insertJob(reviewWorkItem.Id, unit.UnitID, qualityUnit, snapshot, payload); err != nil {
		return fmt.Errorf("insert collaboration assessment job review_work_item_id=%s unit_id=%s: %w", reviewWorkItem.Id, unit.UnitID, err)
	}
	return nil
}

func collaborationAssessmentAlreadyHandled(unit *review.CollaborationAssessmentUnit, snapshot review.CollaborationSourceSnapshot) bool {
	if unit == nil {
		return false
	}
	switch unit.Status {
	case review.CollaborationFailed, review.CollaborationPendingConfirmation, review.CollaborationConfirmed:
	default:
		return false
	}
	return unit.SourceCompletionVersion == snapshot.CompletionVersion &&
		unit.SourceArtifact.ArtifactID == snapshot.ArtifactID &&
		unit.SourceArtifact.Checksum == snapshot.Checksum &&
		unit.SourceArtifact.ContentHash == snapshot.ContentHash
}

func (l *CollaborationAssessmentLogic) upsertWorkItem(qualityUnit *review.QualityReviewUnit) (*model.WorkItems, error) {
	var existingID string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id FROM work_items
		WHERE source_work_item_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
		  AND extra #>> '{review,reviewType}' = ?
		LIMIT 1
	`, qualityUnit.SourceWorkItemID, review.TypeRequirementCollaborationAssessment).Scan(&existingID).Error; err != nil {
		return nil, err
	}
	if strings.TrimSpace(existingID) != "" {
		return &model.WorkItems{Id: existingID}, nil
	}
	var source struct {
		RequirementNodeID string         `gorm:"column:requirement_node_id"`
		AssigneeUserID    sql.NullString `gorm:"column:assignee_user_id"`
		CreatedBy         sql.NullString `gorm:"column:created_by"`
		UpdatedBy         sql.NullString `gorm:"column:updated_by"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT requirement_node_id, assignee_user_id, created_by, updated_by
		FROM work_items WHERE id = ? AND deleted_at IS NULL
	`, qualityUnit.SourceWorkItemID).Scan(&source).Error; err != nil {
		return nil, err
	}
	extra, err := json.Marshal(review.CollaborationReviewExtra())
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	item := &model.WorkItems{
		Id:                uuid.NewString(),
		RequirementId:     qualityUnit.RequirementID,
		RequirementNodeId: source.RequirementNodeID,
		SourceWorkItemId:  sql.NullString{String: qualityUnit.SourceWorkItemID, Valid: true},
		WorkItemType:      review.WorkItemTypeReview,
		Title:             review.CollaborationTitle,
		AssigneeUserId:    source.AssigneeUserID,
		Status:            "in_progress",
		Extra:             string(extra),
		CreatedAt:         now,
		UpdatedAt:         now,
		CreatedBy:         source.CreatedBy,
		UpdatedBy:         source.UpdatedBy,
		StartedAt:         sql.NullTime{Time: now, Valid: true},
	}
	if _, err := l.svcCtx.WorkItemsModel.Insert(l.ctx, item); err != nil {
		var racedID string
		_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
			SELECT id FROM work_items
			WHERE source_work_item_id = ? AND work_item_type = 'review' AND deleted_at IS NULL
			  AND extra #>> '{review,reviewType}' = ?
			LIMIT 1
		`, qualityUnit.SourceWorkItemID, review.TypeRequirementCollaborationAssessment).Scan(&racedID)
		if strings.TrimSpace(racedID) != "" {
			return &model.WorkItems{Id: racedID}, nil
		}
		return nil, err
	}
	return item, nil
}

func (l *CollaborationAssessmentLogic) insertJob(reviewWorkItemID, unitID string, qualityUnit *review.QualityReviewUnit, snapshot review.CollaborationSourceSnapshot, payload []byte) error {
	var existing string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id::text FROM collaboration_assessment_jobs
		WHERE review_work_item_id = ? AND source_completion_version = ? AND source_content_hash = ?
		  AND status IN ('pending', 'processing')
		LIMIT 1
	`, reviewWorkItemID, snapshot.CompletionVersion, snapshot.ContentHash).Scan(&existing).Error; err != nil {
		return err
	}
	if existing != "" {
		return nil
	}
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		INSERT INTO collaboration_assessment_jobs (
			requirement_id, source_work_item_id, review_work_item_id, source_completion_version,
			source_artifact_id, source_artifact_checksum, source_content_hash, unit_id, status, payload, trace_id
		) VALUES (?, ?, ?, ?, NULLIF(?,'')::uuid, ?, ?, ?, 'pending', ?::jsonb, ?)
	`, qualityUnit.RequirementID, qualityUnit.SourceWorkItemID, reviewWorkItemID, snapshot.CompletionVersion,
		nullableUUID(snapshot.ArtifactID), snapshot.Checksum, snapshot.ContentHash, unitID, string(payload), uuid.NewString()).Error
}

func nullableUUID(value string) string {
	if _, err := uuid.Parse(strings.TrimSpace(value)); err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

func (l *CollaborationAssessmentLogic) processJob(job collaborationAssessmentJobRow) error {
	var payload collaborationJobPayload
	_ = json.Unmarshal(job.Payload, &payload)
	snapshot := review.CollaborationSourceSnapshot{
		ArtifactID:        collaborationFirstNonEmpty(payload.ArtifactID, job.SourceArtifactID),
		Checksum:          job.SourceArtifactChecksum,
		ContentHash:       job.SourceContentHash,
		CompletionVersion: job.SourceCompletionVersion,
		Format:            valueOr(payload.Format, "md"),
		Title:             payload.Title,
	}
	startedAt := time.Now()
	unit, err := review.ProcessCollaborationAssessment(l.ctx, review.CollaborationJobInput{
		JobID: job.ID, RequirementID: job.RequirementID, SourceWorkItemID: job.SourceWorkItemID,
		ReviewWorkItemID: job.ReviewWorkItemID, Snapshot: snapshot, TraceID: job.TraceID,
	}, review.CollaborationAssessmentDeps{
		Current:  l.currentView(payload.QualityWorkItemID, snapshot),
		Store:    l.store,
		Generate: l.generate,
	})
	if err != nil {
		_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
			UPDATE collaboration_assessment_jobs
			SET status = 'failed', last_error = ?, locked_at = NULL, updated_at = NOW()
			WHERE id = ?
		`, truncateErr(err), job.ID)
		metrics.ObserveCollaborationAssessmentAttempt("failed", time.Since(startedAt))
		return err
	}
	status := "succeeded"
	if unit != nil && unit.Status == review.CollaborationFailed {
		status = "failed"
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE collaboration_assessment_jobs
		SET status = ?, last_error = '', locked_at = NULL, unit_id = ?, cycle_id = ?, updated_at = NOW()
		WHERE id = ?
	`, status, valueOr(unitID(unit), job.UnitID), valueOr(cycleID(unit), job.CycleID), job.ID).Error; err != nil {
		metrics.ObserveCollaborationAssessmentAttempt("failed", time.Since(startedAt))
		return err
	}
	l.syncCollaborationWorkItem(job.ReviewWorkItemID, unit)
	metrics.ObserveCollaborationAssessmentAttempt(status, time.Since(startedAt))
	if status == "succeeded" {
		l.notifyCollaborationAssessmentSucceeded(job, unit)
	}
	return nil
}

func (l *CollaborationAssessmentLogic) notifyCollaborationAssessmentSucceeded(job collaborationAssessmentJobRow, unit *review.CollaborationAssessmentUnit) {
	if l == nil || l.svcCtx == nil || unit == nil || unit.Status != review.CollaborationPendingConfirmation || l.svcCtx.LarkOpenAPIClient == nil || l.svcCtx.UsersModel == nil {
		return
	}
	var payload collaborationJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil || strings.TrimSpace(payload.QualityWorkItemID) == "" {
		logx.Errorf("[collaboration-assessment] notify skipped: missing quality review work item job=%s", job.ID)
		return
	}
	var target struct {
		AssigneeUserID   sql.NullString `gorm:"column:assignee_user_id"`
		RequirementTitle string         `gorm:"column:requirement_title"`
		RequirementNo    string         `gorm:"column:requirement_no"`
		LeadBusinessID   string         `gorm:"column:lead_business_id"`
		SpaceID          string         `gorm:"column:space_id"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
        SELECT wi.assignee_user_id, r.title AS requirement_title, r.requirement_no,
               COALESCE(r.lead_business_id::text, '') AS lead_business_id,
               COALESCE(p.space_id::text, '') AS space_id
        FROM work_items wi
        JOIN requirements r ON r.id::text = wi.requirement_id::text
        LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
        WHERE wi.id::text = ?::text AND wi.deleted_at IS NULL`, payload.QualityWorkItemID).Scan(&target).Error; err != nil || !target.AssigneeUserID.Valid {
		logx.Errorf("[collaboration-assessment] notify skipped: quality review assignee unavailable quality_work_item=%s err=%v", payload.QualityWorkItemID, err)
		return
	}
	receiveID, receiveIDType, err := resolveCollaborationAssessmentNotificationTarget(l.ctx, target.AssigneeUserID.String, l.svcCtx.UsersModel)
	if err != nil || receiveID == "" || receiveIDType == "" {
		logx.Errorf("[collaboration-assessment] notify skipped: assignee has no Lark identity quality_work_item=%s assignee=%s err=%v", payload.QualityWorkItemID, target.AssigneeUserID.String, err)
		return
	}
	values, err := l.store.GetRound(l.ctx, unit.CurrentRoundID)
	if err != nil || values == nil {
		return
	}
	controlledID := l.svcCtx.Conf().RequirementInteractionPolicy.NormalizedControlledBusinessLineID()
	showGatePay := controlledID == "" || strings.TrimSpace(target.LeadBusinessID) == controlledID
	route := "/project-space/requirements/" + url.PathEscape(job.RequirementID) + "/work-items/" + url.PathEscape(payload.QualityWorkItemID) + "?spaceId=" + url.QueryEscape(target.SpaceID) + "&cardId=__requirement_quality_review__"
	content := collaborationAssessmentCompletionCard(l.svcCtx.Conf().LarkNotify.BoardBaseURL, route, target.RequirementTitle, target.RequirementNo, values.AIResult.Decisions, showGatePay)
	rawUnitID := unitID(unit)
	rawCycleID := cycleID(unit)
	if rawUnitID == "" || rawCycleID == "" || strings.TrimSpace(unit.CurrentRoundID) == "" {
		logx.Errorf("[collaboration-assessment] notify skipped: incomplete idempotency key job=%s", job.ID)
		return
	}
	claimID, err := claimCollaborationAssessmentNotification(l.ctx, l.svcCtx.DefaultDB, rawUnitID, rawCycleID, unit.CurrentRoundID, target.AssigneeUserID.String, receiveID, receiveIDType, []byte(content))
	if err != nil {
		logx.Errorf("[collaboration-assessment] notification claim failed job=%s err=%v", job.ID, err)
		return
	}
	if claimID == "" {
		return
	}
	go func(id, idType, claim string) {
		sendErr := sendCollaborationAssessmentNotification(context.Background(), l.svcCtx.LarkOpenAPIClient, id, idType, content)
		finishCollaborationAssessmentNotification(context.Background(), l.svcCtx.DefaultDB, claim, sendErr)
		if sendErr != nil {
			logx.Errorf("[collaboration-assessment] notify failed work_item=%s user=%s receive_id_type=%s err=%v", payload.QualityWorkItemID, id, idType, sendErr)
		}
	}(receiveID, receiveIDType, claimID)
}

func sendCollaborationAssessmentNotification(ctx context.Context, client larkOpenAPIMessageSender, receiveID, receiveIDType, content string) error {
	return client.SendMessage(ctx, receiveID, receiveIDType, "interactive", content)
}

func resolveCollaborationAssessmentNotificationTarget(ctx context.Context, userID string, usersModel model.UsersModel) (string, string, error) {
	if usersModel == nil || strings.TrimSpace(userID) == "" {
		return "", "", nil
	}
	user, err := usersModel.FindOne(ctx, strings.TrimSpace(userID))
	if err != nil {
		return "", "", err
	}
	receiveID, receiveIDType := larknotify.ExtractUserLarkReceiveIdentity(user)
	return receiveID, receiveIDType, nil
}

func collaborationAssessmentCompletionCard(baseURL, route, title, requirementNo string, decisions review.CollaborationAIDecisions, showGatePay bool) string {
	targetURL := strings.TrimRight(baseURL, "/") + route
	lines := []string{"需求名称：[" + title + "](" + targetURL + ")", "是否需要宣发：" + collaborationDecisionDisplay(decisions.Promotion.Value), "TS 通知形式：" + collaborationNotificationFormDisplay(decisions.TsNotificationForms.Values), "是否需要 SEO 验收：" + collaborationDecisionDisplay(decisions.SeoAcceptance.Value), "是否需要风控验收：" + collaborationDecisionDisplay(decisions.RiskAcceptance.Value), "是否需要安全验收：" + collaborationDecisionDisplay(decisions.SecurityAcceptance.Value)}
	if showGatePay {
		gatePayValue := map[string]string{
			review.CollaborationValueNotInvolved: "不涉及",
			"l0":                                 "L0无感",
			"l1":                                 "L1潜在影响",
			"l2":                                 "L2需改造",
		}[decisions.GatepayContractChange.Value]
		if gatePayValue == "" {
			gatePayValue = decisions.GatepayContractChange.Value
		}
		lines = append(lines, "GatePay 对外契约变更："+gatePayValue)
	}
	body, _ := json.Marshal(map[string]any{"header": map[string]any{"title": map[string]string{"tag": "plain_text", "content": "需求协同项AI预判完成，请确认"}, "template": "blue"}, "elements": []any{map[string]any{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": strings.Join(lines, "\n")}}}})
	return string(body)
}

func collaborationNotificationFormDisplay(values []string) string {
	if len(values) == 0 {
		return "不需要"
	}
	displayed := make([]string, 0, len(values))
	for _, value := range values {
		switch value {
		case review.CollaborationValueNone:
			displayed = append(displayed, "不需要")
		case review.CollaborationValueGroupMessage:
			displayed = append(displayed, "群消息")
		case review.CollaborationValueAnnouncement:
			displayed = append(displayed, "公告")
		case review.CollaborationValueHelpCenterDoc:
			displayed = append(displayed, "帮助中心文档")
		case review.CollaborationValueSpecialTraining:
			displayed = append(displayed, "专项培训")
		default:
			if strings.TrimSpace(value) != "" {
				displayed = append(displayed, value)
			}
		}
	}
	if len(displayed) == 0 {
		return "不需要"
	}
	return strings.Join(displayed, "、")
}

func collaborationDecisionDisplay(value string) string {
	if value == review.CollaborationValueYes {
		return "是"
	}
	return "否"
}

func (l *CollaborationAssessmentLogic) currentView(qualityWorkItemID string, jobSnapshot review.CollaborationSourceSnapshot) func(context.Context, string) (review.CollaborationCurrentView, error) {
	return func(ctx context.Context, sourceWorkItemID string) (review.CollaborationCurrentView, error) {
		qualityStore := review.NewQualityMongoStore(l.svcCtx.MongoDB)
		qualityUnit, err := qualityStore.GetUnitByReviewWorkItem(ctx, qualityWorkItemID)
		if err != nil {
			return review.CollaborationCurrentView{}, err
		}
		if qualityUnit == nil || qualityUnit.Status != review.QualityPassed {
			return review.CollaborationCurrentView{QualityPassed: false}, nil
		}
		qualityLogic := NewRequirementQualityReviewLogic(ctx, l.svcCtx)
		if qualityUnit.WorkingArtifact == nil {
			return review.CollaborationCurrentView{QualityPassed: false}, nil
		}
		markdown, err := qualityLogic.validateCurrentFinal(qualityUnit)
		if err != nil {
			return review.CollaborationCurrentView{QualityPassed: false}, nil
		}
		snapshot := review.CollaborationSourceSnapshot{
			ArtifactID:        markdown.ArtifactID,
			Checksum:          markdown.Checksum,
			ContentHash:       jobSnapshot.ContentHash,
			CompletionVersion: qualityUnit.SourceCompletionVersion,
			Format:            "md",
			Title:             markdown.FileName,
		}
		if qualityUnit.WorkingArtifact != nil && qualityUnit.WorkingArtifact.ArtifactID == markdown.ArtifactID {
			snapshot.ContentHash = qualityUnit.WorkingArtifact.ContentHash
			snapshot.Checksum = qualityUnit.WorkingArtifact.Checksum
		}
		return review.CollaborationCurrentView{QualityPassed: true, Snapshot: snapshot}, nil
	}
}

func (l *CollaborationAssessmentLogic) generate(ctx context.Context, input review.CollaborationExecutionInput) (*review.CollaborationLimenExecution, error) {
	qualityLogic := NewRequirementQualityReviewLogic(ctx, l.svcCtx)
	body, err := qualityLogic.downloadArtifactWithContext(ctx, &review.QualityArtifactRef{
		ArtifactID: input.Snapshot.ArtifactID, Checksum: input.Snapshot.Checksum, Format: input.Snapshot.Format,
	})
	if err != nil {
		return nil, err
	}
	snapshot, err := review.ExtractQualityDocumentSnapshot(input.Snapshot.Format, body)
	if err != nil {
		return nil, err
	}
	input.Snapshot.Body = snapshot.Text
	if input.Snapshot.Title == "" {
		input.Snapshot.Title = "PRD"
	}
	return l.client.ExecuteCollaboration(ctx, input)
}

func (l *CollaborationAssessmentLogic) syncCollaborationWorkItem(reviewWorkItemID string, unit *review.CollaborationAssessmentUnit) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || strings.TrimSpace(reviewWorkItemID) == "" {
		return
	}
	status := "in_progress"
	if unit != nil && unit.Status == review.CollaborationDeleted {
		status = "pending"
	}
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`
		UPDATE work_items SET status = ?, updated_at = NOW()
		WHERE id = ? AND work_item_type = 'review' AND deleted_at IS NULL
	`, status, reviewWorkItemID).Error
}

type collaborationAssessmentJobRow struct {
	ID                      string          `gorm:"column:id"`
	RequirementID           string          `gorm:"column:requirement_id"`
	SourceWorkItemID        string          `gorm:"column:source_work_item_id"`
	ReviewWorkItemID        string          `gorm:"column:review_work_item_id"`
	SourceCompletionVersion string          `gorm:"column:source_completion_version"`
	SourceArtifactID        string          `gorm:"column:source_artifact_id"`
	SourceArtifactChecksum  string          `gorm:"column:source_artifact_checksum"`
	SourceContentHash       string          `gorm:"column:source_content_hash"`
	UnitID                  string          `gorm:"column:unit_id"`
	CycleID                 string          `gorm:"column:cycle_id"`
	Status                  string          `gorm:"column:status"`
	Payload                 json.RawMessage `gorm:"column:payload"`
	TraceID                 string          `gorm:"column:trace_id"`
}

func collaborationFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func unitID(unit *review.CollaborationAssessmentUnit) string {
	if unit == nil {
		return ""
	}
	return unit.UnitID
}

func cycleID(unit *review.CollaborationAssessmentUnit) string {
	if unit == nil {
		return ""
	}
	return unit.CycleID
}

func truncateErr(err error) string {
	if err == nil {
		return ""
	}
	message := err.Error()
	if len(message) > 1000 {
		return message[:1000]
	}
	return message
}
