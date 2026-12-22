package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
)

// createCollaborationCompletionEventInTx records one real requirement completion
// and freezes active requirement tag codes before the surrounding transaction commits.
func createCollaborationCompletionEventInTx(ctx context.Context, tx *gorm.DB, svcCtx *svc.ServiceContext, row *model.Requirements, oldStatus string) error {
	if tx == nil || svcCtx == nil || row == nil || strings.EqualFold(strings.TrimSpace(oldStatus), "DONE") || !strings.EqualFold(strings.TrimSpace(row.Status), "DONE") {
		return nil
	}
	occurredAt := row.CompletedAt.Time.UTC()
	if !row.CompletedAt.Valid || occurredAt.IsZero() {
		occurredAt = row.UpdatedAt.UTC()
	}
	sourceWorkItemID := strings.TrimSpace(row.Id)
	if svcCtx.MongoDB != nil {
		_ = tx.WithContext(ctx).Raw(`SELECT id FROM work_items WHERE requirement_id = ? AND work_item_type <> 'review' AND deleted_at IS NULL ORDER BY created_at ASC, id ASC LIMIT 1`, row.Id).Scan(&sourceWorkItemID).Error
		sourceWorkItemID = strings.TrimSpace(sourceWorkItemID)
	}
	if sourceWorkItemID == "" {
		sourceWorkItemID = row.Id
	}
	completionVersion := sourceWorkItemID + ":" + occurredAt.Format(time.RFC3339Nano)
	requirement := review.CompletionRequirement{
		ID:             row.Id,
		RequirementNo:  row.RequirementNo,
		Title:          row.Title,
		BoardURL:       larknotify.RequirementBoardURL(svcCtx.ConfPtr(), row.Id),
		SpaceName:      "未归属空间",
		ExpectedGoLive: "待定",
		LeadBusiness:   "未填写",
	}
	if row.ExpectedReleaseAt.Valid {
		requirement.ExpectedGoLive = row.ExpectedReleaseAt.Time.UTC().Format("2006-01-02")
	}
	if row.ProjectId.Valid {
		var name string
		_ = tx.WithContext(ctx).Raw(`SELECT s.name FROM projects p JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL WHERE p.id = ? AND p.deleted_at IS NULL LIMIT 1`, row.ProjectId.String).Scan(&name).Error
		if strings.TrimSpace(name) != "" {
			requirement.SpaceName = strings.TrimSpace(name)
		}
	}
	if row.LeadBusinessId.Valid {
		var name string
		_ = tx.WithContext(ctx).Raw(`SELECT name FROM business WHERE id = ? AND deleted_at IS NULL LIMIT 1`, row.LeadBusinessId.String).Scan(&name).Error
		if strings.TrimSpace(name) != "" {
			requirement.LeadBusiness = strings.TrimSpace(name)
		}
	}
	tagCodes := []string{}
	if err := tx.WithContext(ctx).Raw(`SELECT t.code
		FROM requirement_tags rt
		JOIN tags t ON t.id = rt.tag_id
		WHERE rt.requirement_id = ? AND rt.deleted_at IS NULL AND t.deleted_at IS NULL
		ORDER BY rt.created_at ASC, t.code ASC`, row.Id).Scan(&tagCodes).Error; err != nil {
		return err
	}
	ruleConfigs := make([]review.CompletionNotificationRuleConfig, 0, len(svcCtx.Conf().LarkNotify.CollaborationRules))
	for _, config := range svcCtx.Conf().LarkNotify.CollaborationRules {
		enabled := config.Enabled == nil || *config.Enabled
		ruleConfigs = append(ruleConfigs, review.CompletionNotificationRuleConfig{RuleCode: config.RuleCode, TagCodes: config.TagCodes, ChatID: config.ChatID, Enabled: enabled})
	}
	rules, _ := review.CompletionNotificationRulesForTagCodes(requirement, tagCodes, ruleConfigs)
	snapshot := map[string]any{
		"sourceWorkItemId":        sourceWorkItemID,
		"sourceCompletionVersion": completionVersion,
		"tagCodes":                tagCodes,
	}
	snapshotJSON, marshalErr := json.Marshal(snapshot)
	if marshalErr != nil {
		return marshalErr
	}
	actorID := ""
	if row.UpdatedBy.Valid {
		actorID = strings.TrimSpace(row.UpdatedBy.String)
	}
	eventID := review.NewID()
	result := tx.WithContext(ctx).Exec(`INSERT INTO collaboration_completion_events (id, requirement_id, source_work_item_id, source_completion_version, source_artifact_checksum, source_content_hash, collaboration_unit_id, collaboration_cycle_id, collaboration_round_id, collaboration_snapshot, old_status, new_status, event_id, actor_user_id, occurred_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, 'completed', ?, ?, ?) ON CONFLICT (source_work_item_id, source_completion_version) DO NOTHING`, eventID, row.Id, sourceWorkItemID, completionVersion, "", "", "", "", "", string(snapshotJSON), oldStatus, eventID, actorID, occurredAt)
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	for _, rule := range rules {
		if err := tx.WithContext(ctx).Exec(`INSERT INTO collaboration_notification_tasks (completion_event_id, requirement_id, rule_code, target_config_key, message_payload) VALUES (?, ?, ?, ?, ?::jsonb) ON CONFLICT (completion_event_id, rule_code) DO NOTHING`, eventID, row.Id, rule.RuleCode, rule.TargetConfigKey, string(rule.Payload)).Error; err != nil {
			return err
		}
	}
	return nil
}

func unitIDOrEmpty(ok bool, value string) string {
	if ok {
		return value
	}
	return ""
}
func cycleIDOrEmpty(ok bool, value string) string {
	if ok {
		return value
	}
	return ""
}
func roundIDOrEmpty(ok bool, value string) string {
	if ok {
		return value
	}
	return ""
}

// CreateCollaborationCompletionEvent is retained as the small domain seam used by
// isolated tests and non-lifecycle callers.
func CreateCollaborationCompletionEvent(ctx context.Context, tx *gorm.DB, requirementID, sourceWorkItemID, completionVersion, actorID, oldStatus, newStatus string, occurredAt time.Time, req review.CompletionRequirement, confirmation *review.CollaborationConfirmation) error {
	if tx == nil || strings.EqualFold(strings.TrimSpace(oldStatus), "DONE") || !strings.EqualFold(strings.TrimSpace(newStatus), "DONE") {
		return nil
	}
	rules, _ := review.CompletionNotificationRules(confirmation, req)
	eventID := review.NewID()
	snapshot := map[string]any{"sourceWorkItemId": sourceWorkItemID, "sourceCompletionVersion": completionVersion, "confirmation": confirmation}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	result := tx.WithContext(ctx).Exec(`INSERT INTO collaboration_completion_events (id, requirement_id, source_work_item_id, source_completion_version, collaboration_snapshot, old_status, new_status, event_id, actor_user_id, occurred_at) VALUES (?, ?, ?, ?, ?::jsonb, ?, 'completed', ?, ?, ?) ON CONFLICT (source_work_item_id, source_completion_version) DO NOTHING`, eventID, requirementID, sourceWorkItemID, completionVersion, string(raw), oldStatus, eventID, actorID, occurredAt)
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	for _, rule := range rules {
		if err := tx.WithContext(ctx).Exec(`INSERT INTO collaboration_notification_tasks (completion_event_id, requirement_id, rule_code, target_config_key, message_payload) VALUES (?, ?, ?, ?, ?::jsonb) ON CONFLICT (completion_event_id, rule_code) DO NOTHING`, eventID, requirementID, rule.RuleCode, rule.TargetConfigKey, string(rule.Payload)).Error; err != nil {
			return fmt.Errorf("insert collaboration notification task: %w", err)
		}
	}
	return nil
}
