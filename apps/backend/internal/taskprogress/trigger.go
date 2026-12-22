package taskprogress

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
)

type TriggerInput struct {
	WorkItemID      string
	RequirementID   string
	TriggerType     string
	Operation       string
	CommentID       string
	CommentRevision int64
	CommentSource   string
	ChangedFields   []string
}

type triggerTarget struct {
	WorkspaceID   string `gorm:"column:workspace_id"`
	WorkItemID    string `gorm:"column:work_item_id"`
	RequirementID string `gorm:"column:requirement_id"`
}

type triggerEvent struct {
	EventID       string          `json:"event_id"`
	EventType     string          `json:"event_type"`
	SchemaVersion int             `json:"schema_version"`
	OccurredAt    time.Time       `json:"occurred_at"`
	WorkspaceID   string          `json:"workspace_id"`
	WorkItemID    string          `json:"work_item_id"`
	RequirementID string          `json:"requirement_id,omitempty"`
	TriggerType   string          `json:"trigger_type"`
	Operation     string          `json:"operation"`
	Comment       *triggerComment `json:"comment,omitempty"`
	ChangedFields []string        `json:"changed_fields"`
}

type triggerComment struct {
	CommentID       string `json:"comment_id"`
	CommentRevision int64  `json:"comment_revision"`
	SourceType      string `json:"source_type"`
}

func (service *Service) EnableTriggers() {
	if service != nil {
		service.triggerEnabled = true
	}
}

// EnqueueTrigger is the single Backend hook for TaskEngine. Callers invoke it
// only after their own mutation succeeds; when TaskProgress is disabled the
// hook is a no-op, so an unembedded mutation intentionally emits no trigger.
func (service *Service) EnqueueTrigger(ctx context.Context, input TriggerInput) error {
	if service == nil || !service.triggerEnabled {
		return nil
	}
	if !service.Available() {
		return ErrNotConfigured
	}
	targets, err := service.resolveTriggerTargets(ctx, input)
	if err != nil {
		return err
	}
	return service.enqueueTriggerTargets(ctx, input, targets)
}

// EnqueueManualReplay exposes the normal channel/Kafka path for one work item.
// Unlike embedded mutation hooks, manual replay must fail when TaskProgress is
// disabled or the target does not exist so a test invocation cannot be lost.
func (service *Service) EnqueueManualReplay(ctx context.Context, workItemID string) error {
	if service == nil || !service.triggerEnabled || !service.Available() {
		return ErrNotConfigured
	}
	input := TriggerInput{WorkItemID: strings.TrimSpace(workItemID), TriggerType: TriggerManualReplay, Operation: "NONE"}
	targets, err := service.resolveTriggerTargets(ctx, input)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return ErrNotFound
	}
	return service.enqueueTriggerTargets(ctx, input, targets)
}

func (service *Service) enqueueTriggerTargets(ctx context.Context, input TriggerInput, targets []triggerTarget) error {
	if service.triggerWorker == nil {
		return ErrNotConfigured
	}
	for _, target := range targets {
		event := triggerEvent{
			EventID: uuid.NewString(), EventType: "WORK_ITEM_PROGRESS_TRIGGERED", SchemaVersion: 1,
			OccurredAt: service.now(), WorkspaceID: target.WorkspaceID, WorkItemID: target.WorkItemID,
			RequirementID: target.RequirementID, TriggerType: input.TriggerType,
			Operation: defaultOperation(input.Operation), ChangedFields: append([]string(nil), input.ChangedFields...),
		}
		if strings.TrimSpace(input.CommentID) != "" {
			revision := input.CommentRevision
			if revision < 1 {
				revision = 1
			}
			event.Comment = &triggerComment{CommentID: input.CommentID, CommentRevision: revision, SourceType: input.CommentSource}
		}
		payload, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if shouldMarkProjectionWaiting(input) {
			if err := service.db.WithContext(ctx).Exec(`UPDATE task_progress_current
				SET calculation_state='WAITING_AI_RESULT', updated_at=NOW() WHERE work_item_id=?::uuid`, target.WorkItemID).Error; err != nil {
				return err
			}
		}
		row := triggerOutboxRow{ID: event.EventID, WorkspaceID: target.WorkspaceID, WorkItemID: target.WorkItemID,
			Payload: payload, Traceparent: traceparentFromContext(ctx)}
		if service.afterCommit != nil {
			service.afterCommit(func() {
				if err := service.triggerWorker.delivery.Dispatch(context.WithoutCancel(ctx), row); err != nil {
					log.Printf("TaskProgress committed trigger dispatch event_id=%s: %v", row.ID, err)
				}
			})
		} else if err := service.triggerWorker.delivery.Dispatch(ctx, row); err != nil {
			return err
		}
	}
	return nil
}

func shouldMarkProjectionWaiting(input TriggerInput) bool {
	return strings.TrimSpace(input.CommentID) != "" && !strings.EqualFold(strings.TrimSpace(input.Operation), "DELETED")
}

func (service *Service) resolveTriggerTargets(ctx context.Context, input TriggerInput) ([]triggerTarget, error) {
	targets := make([]triggerTarget, 0)
	scope := taskProgressWorkItemScopeSQL("wi")
	historicalScope := taskProgressWorkItemScopeSQL("historical_wi")
	if input.TriggerType != TriggerManualReplay {
		// Automatic Backend hooks only publish ordinary requirement work items.
		scope = "wi.work_item_type = 'requirement'"
		historicalScope = "historical_wi.work_item_type = 'requirement'"
	}
	query := `SELECT p.space_id::text AS workspace_id, wi.id::text AS work_item_id,
		COALESCE(wi.requirement_id::text, '') AS requirement_id
		FROM work_items wi
		JOIN requirements r ON r.id::text=wi.requirement_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'
		JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL
		WHERE wi.deleted_at IS NULL AND ` + scope + ` AND p.space_id IS NOT NULL`
	args := []any{}
	if strings.TrimSpace(input.WorkItemID) != "" {
		query += " AND wi.id::text = ?"
		args = append(args, strings.TrimSpace(input.WorkItemID))
	} else if strings.TrimSpace(input.RequirementID) != "" {
		query += " AND wi.requirement_id::text = ? AND wi.status NOT IN ('completed', 'skipped')"
		requirementID := strings.TrimSpace(input.RequirementID)
		args = append(args, requirementID)
		if input.TriggerType == TriggerRequirementCommentChanged && strings.EqualFold(strings.TrimSpace(input.Operation), "DELETED") {
			query += ` UNION SELECT DISTINCT h.workspace_id::text AS workspace_id,
				h.work_item_id::text AS work_item_id, h.requirement_id::text AS requirement_id
				FROM task_progress_result_history h
				JOIN work_items historical_wi ON historical_wi.id=h.work_item_id AND historical_wi.deleted_at IS NULL
				AND ` + historicalScope + ` AND NULLIF(historical_wi.requirement_id, '') IS NOT NULL
				JOIN requirements historical_r ON historical_r.id::text=historical_wi.requirement_id
				AND historical_r.deleted_at IS NULL AND historical_r.status = 'ACTIVE'
				WHERE h.requirement_id::text = ?`
			args = append(args, requirementID)
		}
	} else {
		return nil, fmt.Errorf("%w: trigger target is required", ErrInvalidResult)
	}
	if err := service.db.WithContext(ctx).Raw(query, args...).Scan(&targets).Error; err != nil {
		return nil, err
	}
	return targets, nil
}

func defaultOperation(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "NONE"
	}
	return value
}

func traceparentFromContext(ctx context.Context) string {
	spanContext := trace.SpanContextFromContext(ctx)
	if !spanContext.IsValid() {
		return ""
	}
	return fmt.Sprintf("00-%s-%s-%02x", spanContext.TraceID(), spanContext.SpanID(), byte(spanContext.TraceFlags()))
}
