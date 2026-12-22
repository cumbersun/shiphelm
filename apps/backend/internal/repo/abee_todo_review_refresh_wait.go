package repo

import (
	"context"
	"fmt"
)

const AbeeTodoReviewRefreshRequired = "REVIEW_REFRESH_REQUIRED"

func abeeTodoPrecheckReviewRefreshable(code string) bool {
	return code == "PRECHECK_FAILED" || code == AbeeTodoReviewRefreshRequired
}

// MarkReviewedRefreshQueued follows the durable resource-queue write. Until
// that independent review rebinds this original item, repeating the same stale
// window cannot succeed and only competes with its recovery for Lark reads.
// A crash before this marker leaves the ordinary retry path intact.
func (r *AbeeTodoRepository) MarkReviewedRefreshQueued(ctx context.Context, item AbeeTodoItem) (bool, error) {
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" || item.RunID == "" || item.SourceMessageID == "" || item.SourceVersion == "" || item.Status != "PRECHECKING" || item.TaskGUID != "" || item.Revision < 1 {
		return false, fmt.Errorf("review wait requires original undispatched claim")
	}
	q := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todos SET last_error_code=?,revision=revision+1,updated_at=now()
 WHERE id=?::uuid AND environment=? AND app_id=? AND run_id=?::uuid AND source_message_id=? AND source_version=? AND revision=?
 AND status='PRECHECK_BLOCKED' AND last_error_code='PRECHECK_FAILED' AND task_guid IS NULL AND locked_until IS NULL
 AND fulfilled_at IS NULL AND completed_at IS NULL AND cancelled_at IS NULL AND deleted_at IS NULL`, AbeeTodoReviewRefreshRequired, item.ID, item.Environment, item.AppID, item.RunID, item.SourceMessageID, item.SourceVersion, item.Revision+1)
	if q.Error != nil {
		return false, q.Error
	}
	return q.RowsAffected == 1, nil
}
