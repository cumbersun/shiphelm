package repo

import (
	"context"
	"fmt"
	"strings"
)

// Claims pace read-only remote recovery. Unknowns without an original pinned
// tasklist stay untouched; no empty-list result can make them creatable again.
func (r *AbeeTodoRepository) ClaimTasklistUnknownCreates(ctx context.Context, environment, appID string, limit, leaseSeconds int) ([]AbeeTodoItem, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || limit < 1 || limit > 100 || leaseSeconds < 1 || leaseSeconds > 900 {
		return nil, fmt.Errorf("invalid TODO tasklist recovery claim")
	}
	var rows []struct{ ID string }
	err := r.db.WithContext(ctx).Raw(`WITH candidates AS (
 SELECT id FROM lark_abee_group_todos WHERE environment=? AND app_id=?
 AND status IN ('CREATE_UNKNOWN','CANCEL_PENDING') AND task_guid IS NULL
 AND source_url IS NOT NULL AND recovery_tasklist_guid IS NOT NULL
 AND (recovery_after IS NULL OR recovery_after<=now())
 ORDER BY recovery_after NULLS FIRST,id LIMIT ? FOR UPDATE SKIP LOCKED
 ) UPDATE lark_abee_group_todos todo SET recovery_after=now()+(? * interval '1 second')
 FROM candidates WHERE todo.id=candidates.id RETURNING todo.id`, environment, appID, limit, leaseSeconds).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("claim TODO tasklist recovery: %w", err)
	}
	items := make([]AbeeTodoItem, 0, len(rows))
	for _, row := range rows {
		item, found, err := r.Load(ctx, row.ID, environment, appID)
		if err != nil {
			return nil, err
		}
		if found && (item.Status == "CREATE_UNKNOWN" || item.Status == "CANCEL_PENDING") && item.TaskGUID == "" {
			items = append(items, item)
		}
	}
	return items, nil
}
