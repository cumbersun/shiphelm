package repo

import (
	"context"
	"fmt"
	"strings"
)

// AbeeTodoQueueHealth exposes unresolved states without reading chat content or
// task descriptions. Counts are scoped to one environment and bot application.
type AbeeTodoQueueHealth struct {
	PrecheckBlocked int64 `gorm:"column:precheck_blocked"`
	CreateUnknown   int64 `gorm:"column:create_unknown"`
	DeleteUnknown   int64 `gorm:"column:delete_unknown"`
	CancelNoGUID    int64 `gorm:"column:cancel_no_guid"`
	PendingDeletes  int64 `gorm:"column:pending_deletes"`
}

func (r *AbeeTodoRepository) QueueHealth(ctx context.Context, environment, appID string) (AbeeTodoQueueHealth, error) {
	var health AbeeTodoQueueHealth
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return health, fmt.Errorf("Abee TODO queue health requires exact app scope")
	}
	err := r.db.WithContext(ctx).Raw(`SELECT
    count(*) FILTER (WHERE status = 'PRECHECK_BLOCKED') AS precheck_blocked,
    count(*) FILTER (WHERE status = 'CREATE_UNKNOWN') AS create_unknown,
    count(*) FILTER (WHERE status = 'DELETE_UNKNOWN') AS delete_unknown,
    count(*) FILTER (WHERE status = 'CANCEL_PENDING' AND task_guid IS NULL) AS cancel_no_guid,
    count(*) FILTER (WHERE status = 'CANCEL_PENDING' AND task_guid IS NOT NULL) AS pending_deletes
FROM lark_abee_group_todos
WHERE environment = ? AND app_id = ?`, environment, appID).Scan(&health).Error
	if err != nil {
		return AbeeTodoQueueHealth{}, fmt.Errorf("read Abee TODO queue health: %w", err)
	}
	return health, nil
}
