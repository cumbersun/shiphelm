package repo

import (
	"context"
	"fmt"
)

// DeferRateLimitedCreate keeps the original intent and schedules a fresh precheck.
// A cancellation during the refused request is final. Stale attempts are fenced.
func (r *AbeeTodoRepository) DeferRateLimitedCreate(ctx context.Context, item AbeeTodoItem, seconds int) (bool, error) {
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" || item.Status != "CREATING" || item.Revision < 1 || item.AttemptCount < 1 || item.CreateToken == "" {
		return false, fmt.Errorf("invalid rate limited attempt")
	}
	if seconds < 60 {
		seconds = 60
	}
	var row struct{ ID string }
	err := r.db.WithContext(ctx).Raw(`UPDATE lark_abee_group_todos
 SET status=CASE WHEN status='CANCEL_PENDING' THEN 'CANCELLED' ELSE 'PENDING' END,
 cancelled_at=CASE WHEN status='CANCEL_PENDING' THEN coalesce(cancelled_at,now()) ELSE cancelled_at END,
 create_after=GREATEST(create_after,now()+GREATEST(?,LEAST(900,GREATEST(60,attempt_count*60)))*interval '1 second'),
 last_error_code='LARK_TASK_RATE_LIMITED',locked_until=NULL,revision=revision+1,updated_at=now()
 WHERE id=?::uuid AND environment=? AND app_id=? AND task_guid IS NULL AND create_token=? AND attempt_count=?
 AND ((status='CREATING' AND revision=?) OR (status='CANCEL_PENDING' AND revision=?)) RETURNING id`, seconds, item.ID, item.Environment, item.AppID, item.CreateToken, item.AttemptCount, item.Revision, item.Revision+1).Scan(&row).Error
	return row.ID == item.ID, err
}
