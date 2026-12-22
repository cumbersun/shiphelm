package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// Persist every committed dependency transition, including intermediate states
// between observer ticks. Do not lock feedback rows while a dependency is locked:
// progression locks them in the opposite order. This path only snapshots readers
// and appends delivery intents; the existing worker alone decides advancement.
func enqueueFeedbackDependencyNotifications(ctx context.Context, service *svc.ServiceContext, command CreateActivityEventCommand) error {
	if service.FeedbackRepo == nil {
		return nil
	}
	column := ""
	switch {
	case command.ObjectType == "bug" && command.EventType == "bug_status_changed":
		column = "bug_id"
	case command.ObjectType == "requirement" && (command.EventType == "requirement_status_changed" || command.EventType == "requirement_terminated"):
		// Requirement activity also uses this event for display-only node
		// transitions (e.g. designing -> awaiting review) while status stays
		// ACTIVE. Only lifecycle completion/termination or their reversal is a
		// dependency status change; keep the requirement's own activity intact.
		if command.EventType != "requirement_terminated" && !feedbackRequirementLifecycleChanged(command.Detail) {
			return nil
		}
		column = "requirement_id"
	default:
		return nil
	}
	var rows []repo.FeedbackTicketRecord
	if err := service.DefaultDB.WithContext(ctx).Table("feedback_tickets f").Select("DISTINCT f.*").Joins("JOIN feedback_links link ON link.feedback_id=f.id AND link.deleted_at IS NULL").Where("f.deleted_at IS NULL AND f.terminated_at IS NULL").Where("link."+column+"=?", command.ObjectID).Order("f.id").Find(&rows).Error; err != nil {
		return err
	}
	l := NewLifecycleAPILogic(ctx, service)
	queue := repo.NewFeedbackProgressionRepository(service.DefaultDB)
	for _, row := range rows {
		targets, err := queue.Dependencies(ctx, &row, false)
		if err != nil {
			return err
		}
		job := &repo.FeedbackProgressionJob{ID: command.OperationID, FeedbackID: row.ID, ProcessingGeneration: row.ProcessingGeneration}
		// Identical revision keys intentionally match the observer's fallback. Its
		// eventual read and delivery retries reuse the existing provider UUID.
		if err := l.writeFeedbackProgressionEvent(&row, job, targets, feedbackDependencyRevision(targets), "linked_status_changed", nil, ""); err != nil {
			return err
		}
	}
	return nil
}

func feedbackRequirementLifecycleChanged(detail *ActivityEventDetailInput) bool {
	if detail == nil {
		return false
	}
	terminal := func(value any) bool {
		switch strings.ToUpper(strings.TrimSpace(fmt.Sprint(value))) {
		case "DONE", "TERMINATED", "已完成", "已终止":
			return true
		}
		return false
	}
	for _, change := range detail.Changes {
		if change.Field == "status" && fmt.Sprint(change.OldValue) != fmt.Sprint(change.NewValue) && (terminal(change.OldValue) || terminal(change.NewValue)) {
			return true
		}
	}
	return false
}

// Concurrent dependency transactions can observe different aggregate snapshots.
// Suppress the observer's aggregate follow-up when each current dependency
// revision was already represented in a persisted notification intent. A later
// timestamp-only touch may reuse the latest state notice since this observation;
// historical same-state notices cannot hide a new transition after the baseline.
func feedbackDependencyNoticesCovered(ctx context.Context, db *gorm.DB, row *repo.FeedbackTicketRecord, targets []repo.FeedbackDependency, observedAt time.Time) (bool, error) {
	if len(targets) == 0 {
		return false, nil
	}
	type state struct {
		ID, Kind, Status string
		Deleted, Missing bool
		UpdatedAt        time.Time
	}
	states := make([]state, 0, len(targets))
	for _, target := range targets {
		states = append(states, state{target.ID, target.Kind, target.Status, target.Deleted, target.Missing, target.UpdatedAt})
	}
	raw, err := json.Marshal(states)
	if err != nil {
		return false, err
	}
	var covered bool
	err = db.WithContext(ctx).Raw(`WITH notices AS (
        SELECT created_at, event_payload #> '{detail,detailTarget,dependencies}' AS dependencies
        FROM activity_outbox
        WHERE event_payload->>'objectId'=?
          AND event_payload->>'actionType'='linked_status_changed'
          AND event_payload->>'dedupeKey' LIKE ?
    ), latest AS (
        SELECT DISTINCT ON (dependency->>'ID', dependency->>'Kind') dependency, created_at
        FROM notices CROSS JOIN LATERAL jsonb_array_elements(dependencies) AS dependency
        ORDER BY dependency->>'ID', dependency->>'Kind',
                 (dependency->>'UpdatedAt')::timestamptz DESC, created_at DESC
    ) SELECT NOT EXISTS (
        SELECT 1 FROM jsonb_array_elements(?::jsonb) AS target
        WHERE NOT EXISTS (SELECT 1 FROM notices WHERE dependencies @> jsonb_build_array(target))
          AND NOT EXISTS (
              SELECT 1 FROM latest
              WHERE created_at >= ?
                AND dependency @> (target - 'UpdatedAt')
                AND (dependency->>'UpdatedAt')::timestamptz <= (target->>'UpdatedAt')::timestamptz
          )
    )`, row.ID, fmt.Sprintf("feedback:%s:%d:codrive-state:%%", row.ID, row.ProcessingGeneration), string(raw), observedAt).Scan(&covered).Error
	return covered, err
}
