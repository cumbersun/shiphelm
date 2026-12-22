package repo

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// ReadAbeeDailyManualJob exposes only the target group's manual test job state.
func ReadAbeeDailyManualJob(ctx context.Context, db *gorm.DB, environment, appID, chatID, runID string) (AbeeDailySummaryJob, bool, error) {
	if db == nil || environment != "test" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || strings.TrimSpace(runID) == "" {
		return AbeeDailySummaryJob{}, false, fmt.Errorf("complete manual Abee job scope is required")
	}
	var job AbeeDailySummaryJob
	err := db.WithContext(ctx).Raw(`
SELECT id::text AS id, environment, app_id, chat_id, local_date, run_kind, debug_run_id,
       window_start, window_end, status, phase, attempt_count, last_error_code, no_publish_reason
FROM lark_abee_daily_summary_jobs
WHERE environment = ? AND app_id = ? AND chat_id = ? AND run_kind = 'debug' AND debug_run_id = ?
LIMIT 1`, environment, strings.TrimSpace(appID), strings.TrimSpace(chatID), strings.TrimSpace(runID)).Scan(&job).Error
	if err != nil {
		return AbeeDailySummaryJob{}, false, fmt.Errorf("read manual Abee job: %w", err)
	}
	return job, job.ID != "", nil
}
