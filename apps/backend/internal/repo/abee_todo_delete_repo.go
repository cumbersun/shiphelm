package repo

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ClaimPendingDeletes serializes remote deletion by GUID. Items without a
// GUID remain pending reconciliation and are never treated as deleted.
func (r *AbeeTodoRepository) ClaimPendingDeletes(ctx context.Context, environment, appID string, limit, leaseSeconds int) ([]AbeeTodoItem, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		limit < 1 || limit > 100 || leaseSeconds < 1 || leaseSeconds > 900 {
		return nil, fmt.Errorf("Abee TODO delete claim requires scoped database, limit and lease")
	}
	items := make([]AbeeTodoItem, 0, limit)
	err := r.db.WithContext(ctx).Raw(`
WITH candidates AS (
    SELECT id FROM lark_abee_group_todos
    WHERE environment = ? AND app_id = ? AND status = 'CANCEL_PENDING'
      AND task_guid IS NOT NULL AND deleted_at IS NULL
    ORDER BY updated_at, cancelled_at, created_at
    LIMIT ? FOR UPDATE SKIP LOCKED
)
UPDATE lark_abee_group_todos AS todo
SET status = 'DELETING', locked_until = now() + (? * interval '1 second'),
    revision = revision + 1, updated_at = now()
FROM candidates WHERE todo.id = candidates.id
RETURNING todo.id, todo.environment, todo.app_id, todo.chat_id,
    todo.source_message_id, coalesce(todo.task_guid, '') AS task_guid,
    todo.status, todo.revision, todo.locked_until, todo.cancelled_at,
    todo.completed_at`, environment, appID, limit, leaseSeconds).Scan(&items).Error
	if err != nil {
		return nil, fmt.Errorf("claim Abee TODO deletes: %w", err)
	}
	return items, nil
}

// FinishClaimedDelete records only the observed result. A failed request may
// have succeeded remotely, so it moves to DELETE_UNKNOWN without retrying.
func (r *AbeeTodoRepository) FinishClaimedDelete(ctx context.Context, item AbeeTodoItem, confirmed bool) (bool, error) {
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" ||
		item.Status != "DELETING" || strings.TrimSpace(item.TaskGUID) == "" || item.Revision < 1 {
		return false, fmt.Errorf("Abee TODO delete result requires a claimed GUID")
	}
	status, code := "DELETE_UNKNOWN", "DELETE_RESULT_UNKNOWN"
	if confirmed {
		status, code = "CANCELLED", ""
	}
	var row struct {
		Revision int64 `gorm:"column:revision"`
	}
	result := r.db.WithContext(ctx).Raw(`UPDATE lark_abee_group_todos
SET status = ?, locked_until = NULL, last_error_code = ?,
    deleted_at = CASE WHEN ? THEN coalesce(deleted_at, now()) ELSE deleted_at END,
    revision = revision + 1, updated_at = now()
WHERE id = ?::uuid AND environment = ? AND app_id = ? AND revision = ?
  AND status = 'DELETING' AND task_guid = ? AND locked_until > now()
RETURNING revision`, status, code, confirmed, item.ID, item.Environment, item.AppID,
		item.Revision, item.TaskGUID).Scan(&row)
	if result.Error != nil {
		return false, fmt.Errorf("finish Abee TODO delete: %w", result.Error)
	}
	return result.RowsAffected == 1 && row.Revision == item.Revision+1, nil
}

// Expired delete claims are uncertain even if no response was persisted.
func (r *AbeeTodoRepository) MarkExpiredDeletesUnknown(ctx context.Context, environment, appID string) (int64, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return 0, fmt.Errorf("Abee TODO delete recovery requires database and app scope")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todos
SET status = 'DELETE_UNKNOWN', locked_until = NULL,
    last_error_code = 'DELETE_RESULT_UNKNOWN', revision = revision + 1, updated_at = now()
WHERE environment = ? AND app_id = ? AND status = 'DELETING' AND locked_until <= now()`, environment, appID)
	if result.Error != nil {
		return 0, fmt.Errorf("mark expired Abee TODO deletes unknown: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// PrepareClaimedDelete durably preserves positive remote completion evidence
// before DELETE can destroy it. Existing history is retained even after undo.
// No revision bump: this is a precondition of the same DELETING attempt.
func (r *AbeeTodoRepository) PrepareClaimedDelete(ctx context.Context, item AbeeTodoItem, completed *time.Time) (bool, error) {
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" || item.Status != "DELETING" || strings.TrimSpace(item.TaskGUID) == "" || item.Revision < 1 || completed != nil && (completed.IsZero() || completed.After(time.Now().Add(2*time.Minute))) {
		return false, fmt.Errorf("Abee TODO deletion preparation requires exact claim and real completion time")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todos SET completed_at=coalesce(completed_at,?),last_error_code='',updated_at=now()
 WHERE id=?::uuid AND environment=? AND app_id=? AND revision=? AND status='DELETING' AND task_guid=? AND locked_until>now()`, completed, item.ID, item.Environment, item.AppID, item.Revision, item.TaskGUID)
	return result.RowsAffected == 1, result.Error
}

// DeferUnsentDelete is used only before a DELETE was dispatched. A definitive
// read/preparation failure is retryable; it is not an unknown DELETE result.
// The revision fence also protects against a newer expired-claim recovery.
func (r *AbeeTodoRepository) DeferUnsentDelete(ctx context.Context, item AbeeTodoItem) (bool, error) {
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" || item.Status != "DELETING" || strings.TrimSpace(item.TaskGUID) == "" || item.Revision < 1 {
		return false, fmt.Errorf("Abee TODO unsent delete requires exact claimed GUID")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todos SET status='CANCEL_PENDING',locked_until=NULL,last_error_code='DELETE_FACT_UNAVAILABLE',revision=revision+1,updated_at=now()
 WHERE id=?::uuid AND environment=? AND app_id=? AND revision=? AND status='DELETING' AND task_guid=?`, item.ID, item.Environment, item.AppID, item.Revision, item.TaskGUID)
	return result.RowsAffected == 1, result.Error
}
