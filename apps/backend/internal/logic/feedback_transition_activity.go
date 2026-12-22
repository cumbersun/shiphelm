package logic

import (
	"slices"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	feedbackTransitionEventIDPrefix = "synthetic:feedback_"
	feedbackRollbackEventIDPrefix   = "synthetic:feedback_rollback:"
)

type feedbackTransitionActivityReceipt struct {
	OperationID string
	Action      string `gorm:"column:action_type"`
	EventID     string
	Version     int64
	CreatedAt   time.Time
	ActorID     string
	ActorName   string
	FromStage   string
	ToStage     string
}

type feedbackTransitionKey struct {
	eventType   string
	operationID string
}

func (receipt feedbackTransitionActivityReceipt) key() feedbackTransitionKey {
	return feedbackTransitionKey{"feedback_" + receipt.Action, receipt.OperationID}
}

// The feedback transition and its receipt commit together. Use that receipt
// when the asynchronous activity projection is missing, without rewriting it.
func (l *ActivityLogic) mergeCommittedFeedbackTransitions(id string, cursor *activityCursor, limit int, events []activityEventDocument) []activityEventDocument {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return events
	}
	var lowerBound time.Time
	if len(events) >= limit {
		lowerBound = events[limit-1].OccurredAt.UTC().Truncate(time.Millisecond)
	}
	for receiptCursor := cursor; ; {
		receipts, err := l.listFeedbackTransitionReceipts(id, receiptCursor, lowerBound, limit)
		if err != nil {
			logx.WithContext(l.ctx).Errorf("load feedback transition activity: %v", err)
			return events
		}
		events, err = l.mergeFeedbackTransitionBatch(id, cursor, events, receipts)
		if err != nil {
			logx.WithContext(l.ctx).Errorf("check feedback transition projections: %v", err)
			return events
		}
		if len(receipts) < limit {
			return events
		}
		last := receipts[len(receipts)-1]
		next := activityCursor{OccurredAt: last.CreatedAt.UnixMilli(), Sequence: last.Version, ID: last.EventID}
		if len(events) >= limit && !activityCursorAllows(mergeActivityTimelineEntries(nil, events)[limit-1], &next, false) {
			return events
		}
		receiptCursor = &next
	}
}

func (l *ActivityLogic) listFeedbackTransitionReceipts(id string, cursor *activityCursor, lowerBound time.Time, limit int) ([]feedbackTransitionActivityReceipt, error) {
	const timestamp = `date_trunc('milliseconds', created_at)`
	query := `SELECT operation_id, action_type, event_id, version, created_at, actor_id, actor_name, from_stage, to_stage
		FROM (
			SELECT context ->> 'operationId' AS operation_id, action_type, created_at,
				COALESCE(actor_id::text, '') AS actor_id, COALESCE(actor_name, '') AS actor_name,
				transition.from_stage, transition.to_stage,
				COALESCE((context ->> 'versionAfter')::bigint, 0) AS version,
				(CASE action_type WHEN 'rollback_node' THEN ? ELSE ? || action_type || ':' END || (context ->> 'operationId')) COLLATE "C" AS event_id
			FROM audit_logs
			CROSS JOIN LATERAL (
				SELECT field ->> 'oldValue' AS from_stage, field ->> 'newValue' AS to_stage
				FROM jsonb_array_elements(CASE WHEN jsonb_typeof(context -> 'changes') = 'array'
					THEN context -> 'changes' ELSE '[]'::jsonb END) AS changes(field)
				WHERE field ->> 'field' = 'stage' AND field ->> 'oldValue' <> field ->> 'newValue'
				AND field ->> 'visible' IS DISTINCT FROM 'false'
				LIMIT 1
			) AS transition
			WHERE resource_type = 'FEEDBACK' AND resource_id = ?
			AND action_type IN ('accept', 'submit_issue_evaluation', 'submit_processing', 'confirm_pass', 'return_processing', 'return_confirmation', 'close', 'rollback_node')
			AND context ->> 'recordKind' = 'feedback_mutation'
			AND context ->> 'operationId' <> ''
			UNION ALL
			SELECT operation_id, action, submitted_at, '', '', 'processing', 'pending_confirmation', submitted_version,
				(? || operation_id) COLLATE "C" AS event_id
			FROM feedback_node_submissions WHERE feedback_id = ? AND action = 'auto_advance' AND operation_id <> ''
		) AS receipts WHERE TRUE`
	args := []any{feedbackRollbackEventIDPrefix, feedbackTransitionEventIDPrefix, id, feedbackTransitionEventIDPrefix + "auto_advance:", id}
	if cursor != nil {
		at := time.UnixMilli(cursor.OccurredAt).UTC()
		query += ` AND (` + timestamp + ` < ? OR (` + timestamp + ` = ? AND (version < ? OR (version = ? AND event_id < ?))))`
		args = append(args, at, at, cursor.Sequence, cursor.Sequence, cursor.ID)
	}
	if !lowerBound.IsZero() {
		query += ` AND created_at >= ?`
		args = append(args, lowerBound)
	}
	query += ` ORDER BY ` + timestamp + ` DESC, version DESC, event_id DESC LIMIT ?`
	var receipts []feedbackTransitionActivityReceipt
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(query, append(args, limit)...).Scan(&receipts).Error
	return receipts, err
}

func (l *ActivityLogic) mergeFeedbackTransitionBatch(id string, cursor *activityCursor, events []activityEventDocument, receipts []feedbackTransitionActivityReceipt) ([]activityEventDocument, error) {
	projected := make(map[feedbackTransitionKey]bool)
	for _, event := range events {
		if event.OperationID != "" {
			projected[feedbackTransitionKey{event.EventType, event.OperationID}] = true
		}
	}
	ids := make([]string, 0, len(receipts))
	var eventTypes []string
	missing := make(map[feedbackTransitionKey]bool)
	for _, receipt := range receipts {
		key := receipt.key()
		if projected[key] {
			continue
		}
		missing[key] = true
		if !slices.Contains(ids, receipt.OperationID) {
			ids = append(ids, receipt.OperationID)
		}
		if !slices.Contains(eventTypes, key.eventType) {
			eventTypes = append(eventTypes, key.eventType)
		}
	}
	if len(ids) == 0 {
		return events, nil
	}
	// Audit and projection timestamps can straddle a cursor. Check both
	// before adding a fallback so one operation cannot appear on two pages.
	matches, err := l.store.ListEvents(l.ctx, activityTimelineFilter{ObjectType: "feedback", ObjectID: id, EventTypes: eventTypes, OperationIDs: ids, PageSize: len(missing)})
	if err != nil {
		return events, err
	}
	for _, event := range l.filterAndHydrateEvents(matches) {
		key := feedbackTransitionKey{event.EventType, event.OperationID}
		if !missing[key] {
			continue
		}
		if activityCursorAllows(activityTimelineEntry{id: event.EventID, occurredAt: event.OccurredAt, sequence: event.Sequence}, cursor, false) {
			events = append(events, event)
		}
		delete(missing, key)
	}
	actors := make(map[string]activityEventActor)
	for _, receipt := range receipts {
		key := receipt.key()
		if !missing[key] {
			continue
		}
		if event, ok := l.feedbackTransitionActivity(id, receipt, actors); ok {
			events = append(events, event)
			delete(missing, key)
		}
	}
	return events, nil
}

func (l *ActivityLogic) feedbackTransitionActivity(id string, receipt feedbackTransitionActivityReceipt, actors map[string]activityEventActor) (activityEventDocument, bool) {
	if !isFeedbackTransitionStagePair(receipt.Action, receipt.FromStage, receipt.ToStage) || receipt.ActorID == "" && receipt.Action != "auto_advance" {
		return activityEventDocument{}, false
	}
	actor, cached := actors[receipt.ActorID]
	if receipt.Action == "auto_advance" {
		actor, _ = newActivityEventService(nil, nil).snapshotActor(l.ctx, ActivityEventActorInput{Type: activityActorSystem, SystemKey: "feedback_progression"})
	} else if !cached {
		actor = activityEventActor{ID: receipt.ActorID, Type: activityActorUser, Name: strings.TrimSpace(receipt.ActorName)}
		if actor.Name == "" {
			actor.Name = "已注销用户"
			if found, err := newActivityEventService(l.svcCtx.UsersModel, nil).snapshotActor(l.ctx, ActivityEventActorInput{Type: activityActorUser, UserID: receipt.ActorID}); err == nil {
				actor = found
			}
		}
		actors[receipt.ActorID] = actor
	}
	at := receipt.CreatedAt.UTC().Truncate(time.Millisecond)
	eventType := receipt.key().eventType
	target := map[string]any{"feedbackId": id, "sourceEventId": receipt.OperationID}
	detail := enrichActivityEventDetail(l.ctx, nil, "feedback", eventType, &ActivityEventDetailInput{
		Changes: []ActivityFieldChange{{Field: "stage", Label: "状态", OldValue: receipt.FromStage, NewValue: receipt.ToStage}}, DetailTarget: target,
	})
	return activityEventDocument{
		EventID: receipt.EventID, OperationID: receipt.OperationID,
		ObjectType: "feedback", ObjectID: id, EventType: eventType, ActionType: receipt.Action,
		Actor: actor, Detail: detail, DetailTarget: target, Summary: renderActivitySummaryFromDetail("feedback", eventType, detail),
		OccurredAt: at, CreatedAt: at, Sequence: receipt.Version, Source: "synthetic", Status: "synthetic",
	}, true
}

func isFeedbackTransitionStagePair(action, before, after string) bool {
	switch action {
	case "rollback_node":
		return isFeedbackRollbackStagePair(before, after)
	case "return_processing":
		return before == "pending_confirmation" && after == "processing"
	case "return_confirmation":
		return before == "pending_review" && after == "pending_confirmation"
	case "confirm_pass":
		return before == "pending_confirmation" && after == "pending_review"
	case "close":
		return before == "pending_review" && after == "closed"
	case "accept":
		return before == "pending_acceptance" && after == "processing"
	case "submit_issue_evaluation", "submit_processing", "auto_advance":
		return before == "processing" && after == "pending_confirmation"
	default:
		return false
	}
}

func isFeedbackRollbackStagePair(before, after string) bool {
	switch before {
	case "processing":
		return after == "pending_acceptance"
	case "pending_confirmation":
		return after == "processing"
	case "pending_review":
		return after == "pending_confirmation"
	default:
		return false
	}
}
