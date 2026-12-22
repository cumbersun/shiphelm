package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (r *AbeeTodoRepository) ClaimTaskStatusEvents(ctx context.Context, environment, appID string, limit int, lock time.Duration) ([]AbeeTodoTaskStatusEvent, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || limit < 1 || limit > 100 || lock < time.Second || lock > 15*time.Minute {
		return nil, fmt.Errorf("Abee TODO task status claim requires valid app scope")
	}
	claimed := make([]AbeeTodoTaskStatusEvent, 0, limit)
	token := uuid.NewString()
	err := r.db.WithContext(ctx).Raw(`
WITH candidates AS (
    SELECT id FROM lark_abee_group_todo_task_status_events
    WHERE environment = ? AND app_id = ? AND available_at <= now()
      AND (status IN ('PENDING', 'RETRY') OR (status = 'PROCESSING' AND locked_until <= now()))
    ORDER BY available_at, created_at
    LIMIT ? FOR UPDATE SKIP LOCKED
)
UPDATE lark_abee_group_todo_task_status_events AS event
SET status = 'PROCESSING', claim_token = ?::uuid,
    locked_until = now() + (? * interval '1 second'),
    attempt_count = attempt_count + 1, updated_at = now()
FROM candidates WHERE event.id = candidates.id
RETURNING event.id::text AS id, event.environment, event.app_id, event.event_id,
    event.task_guid, event.trigger_type, COALESCE(event.object_type, 0) AS object_type, event.attempt_count AS attempts`, environment, appID, limit, token, int(lock.Seconds())).Scan(&claimed).Error
	if err != nil {
		return nil, fmt.Errorf("claim Abee TODO task status events: %w", err)
	}
	for i := range claimed {
		claimed[i].ClaimToken = token
	}
	return claimed, nil
}

// EnqueueTaskStatusReconciliations adds a bounded sweep of locally active tasks
// whose last verified remote read is older than interval. Active webhook or
// retry rows suppress a duplicate reconciliation until they finish.
func (r *AbeeTodoRepository) EnqueueTaskStatusReconciliations(ctx context.Context, environment, appID string, limit int, interval time.Duration) (int64, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || limit < 1 || limit > 100 || interval < time.Minute || interval > time.Hour {
		return 0, fmt.Errorf("Abee TODO status reconciliation requires bounded scope")
	}
	result := r.db.WithContext(ctx).Exec(`
WITH candidates AS (
    SELECT todo.environment, todo.app_id, todo.task_guid,
           'reconcile-' || substr(md5(todo.task_guid), 1, 32) || '-' ||
             floor(extract(epoch FROM now()) / ?)::bigint::text AS event_id
    FROM lark_abee_group_todos todo
    WHERE todo.environment = ? AND todo.app_id = ?
      AND todo.status IN ('CREATED', 'COMPLETED')
      AND todo.task_guid IS NOT NULL AND btrim(todo.task_guid) <> ''
      AND todo.cancelled_at IS NULL
      AND NOT EXISTS (
          SELECT 1 FROM lark_abee_group_todo_sources source
          WHERE source.environment = todo.environment AND source.app_id = todo.app_id
            AND source.chat_id = todo.chat_id AND source.source_message_id = todo.source_message_id
            AND source.recalled_at IS NOT NULL
      )
      AND NOT EXISTS (
          SELECT 1 FROM lark_abee_group_todo_task_status_events active
          WHERE active.environment = todo.environment AND active.app_id = todo.app_id
            AND active.task_guid = todo.task_guid AND active.status IN ('PENDING', 'PROCESSING', 'RETRY')
      )
      AND NOT EXISTS (
          SELECT 1 FROM lark_abee_group_todo_task_status_events recent
          WHERE recent.environment = todo.environment AND recent.app_id = todo.app_id
            AND recent.task_guid = todo.task_guid
            AND recent.checked_at > now() - (? * interval '1 second')
      )
      AND NOT EXISTS (
          SELECT 1 FROM lark_abee_group_todo_task_status_events invalid
          WHERE invalid.environment = todo.environment AND invalid.app_id = todo.app_id
            AND invalid.task_guid = todo.task_guid AND invalid.status = 'IGNORED'
            AND invalid.last_error_code = 'IDENTITY_MISMATCH'
      )
    ORDER BY todo.updated_at, todo.created_at, todo.id
    LIMIT ?
)
INSERT INTO lark_abee_group_todo_task_status_events
    (environment, app_id, event_id, task_guid, trigger_type, object_type, status, available_at)
SELECT environment, app_id, event_id, task_guid, 'RECONCILE', NULL, 'PENDING', now()
FROM candidates
ON CONFLICT (environment, app_id, event_id) DO NOTHING`, int64(interval.Seconds()), environment, appID, int64(interval.Seconds()), limit)
	if result.Error != nil {
		return 0, fmt.Errorf("enqueue Abee TODO task status reconciliation: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// FinishTaskStatusEvent atomically records the readback and applies only a
// current CREATED/COMPLETED transition. Cancellation and deletion always win.
func (r *AbeeTodoRepository) FinishTaskStatusEvent(ctx context.Context, event AbeeTodoTaskStatusEvent, status string, remoteUpdatedAt time.Time, completedAt *time.Time, checkedAt time.Time, errCode string) (bool, error) {
	if r == nil || r.db == nil || event.ID == "" || event.ClaimToken == "" || checkedAt.IsZero() || (status != "todo" && status != "done" && status != "") || (status != "" && remoteUpdatedAt.IsZero()) || (status == "done" && (completedAt == nil || completedAt.IsZero())) {
		return false, fmt.Errorf("finish Abee TODO task status event requires verified readback")
	}
	nextEvent := "OBSERVED"
	if status == "" {
		nextEvent = "IGNORED"
	}
	if errCode != "" {
		nextEvent = "RETRY"
	}
	var remoteUpdated any
	if !remoteUpdatedAt.IsZero() {
		remoteUpdated = remoteUpdatedAt.UTC()
	}
	tx := r.db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return false, tx.Error
	}
	defer tx.Rollback()
	result := tx.Exec(`UPDATE lark_abee_group_todo_task_status_events
SET status = CASE
        WHEN ? = 'IDENTITY_MISMATCH' THEN 'IGNORED'
        WHEN ? IN ('REMOTE_TASK_NOT_FOUND', 'REMOTE_SCOPE_DENIED', 'REMOTE_READ_UNVERIFIED') THEN 'UNVERIFIED'
        WHEN ? = 'RETRY' AND attempt_count >= 12 THEN 'UNVERIFIED'
        ELSE ? END,
    claim_token = NULL, locked_until = NULL,
    available_at = CASE WHEN ? = 'RETRY' AND attempt_count < 12 THEN now() + LEAST(attempt_count, 30) * interval '10 seconds' ELSE available_at END,
    observed_status = NULLIF(?, ''), remote_updated_at = ?,
    remote_completed_at = ?, checked_at = ?, last_error_code = ?, updated_at = now()
WHERE id = ?::uuid AND status = 'PROCESSING' AND claim_token = ?::uuid`, errCode, errCode, errCode, nextEvent, errCode, status, remoteUpdated, completedAt, checkedAt.UTC(), errCode, event.ID, event.ClaimToken)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected != 1 {
		return false, nil
	}
	if errCode == "" && status != "" {
		nextTodo := "CREATED"
		var completed any
		if status == "done" {
			nextTodo, completed = "COMPLETED", completedAt.UTC()
		}
		if err := tx.Exec(`UPDATE lark_abee_group_todos
SET status = ?, completed_at = ?, revision = revision + 1, updated_at = now()
WHERE environment = ? AND app_id = ? AND task_guid = ?
  AND status IN ('CREATED', 'COMPLETED') AND cancelled_at IS NULL
  AND (status IS DISTINCT FROM ? OR completed_at IS DISTINCT FROM ?::timestamptz)
  AND EXISTS (SELECT 1 FROM lark_abee_group_todo_sources source
      WHERE source.environment = lark_abee_group_todos.environment
        AND source.app_id = lark_abee_group_todos.app_id
        AND source.chat_id = lark_abee_group_todos.chat_id
        AND source.source_message_id = lark_abee_group_todos.source_message_id
        AND source.recalled_at IS NULL)`, nextTodo, completed, event.Environment, event.AppID, event.TaskGUID, nextTodo, completed).Error; err != nil {
			return false, err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return false, err
	}
	return true, nil
}
