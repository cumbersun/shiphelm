package repo

import (
	"context"
	"fmt"
	"time"
)

// Read-only retrieval candidates, never authority to select or mutate a Task.
// Current group generation and campaign are exact; the result is bounded.
type AbeeTodoRecentTaskSource struct {
	SourceMessageID string
	SourceVersion   string
	RunID           string
	RecognizedAt    time.Time
	ActionsJSON     string
}

func (r *AbeeTodoRepository) RecentCreatedTaskSources(ctx context.Context, environment, app, chat, kind, campaign string, generation int, before time.Time, limit int) ([]AbeeTodoRecentTaskSource, bool, error) {
	if r == nil || r.db == nil || environment == "" || app == "" || chat == "" || generation < 1 || before.IsZero() || limit < 1 || limit > 1000 || (kind != "daily" && kind != "debug") || (kind == "debug") != (campaign != "") {
		return nil, false, fmt.Errorf("recent Task context requires exact bounded scope")
	}
	var rows []AbeeTodoRecentTaskSource
	err := r.db.WithContext(ctx).Raw(`SELECT source_message_id,source_version,run_id,recognized_at,actions_json FROM (
 SELECT DISTINCT ON (source_message_id) source_message_id,source_version,run_id,recognized_at,id,
 jsonb_agg(jsonb_build_object('action',summary,'assignee_open_id',assignee_open_id,'assignee_open_ids',assignee_open_ids,'due_date',due_date,'due_at',due_at)) OVER (PARTITION BY source_message_id,source_version ORDER BY id ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING) AS actions_json
 FROM lark_abee_group_todos WHERE environment=? AND app_id=? AND chat_id=?
 AND membership_generation=? AND run_kind=? AND debug_run_id=? AND status='CREATED'
 AND task_guid<>'' AND completed_at IS NULL AND cancelled_at IS NULL AND deleted_at IS NULL
 AND recognized_at < ? ORDER BY source_message_id,recognized_at DESC,id DESC
 ) AS recent ORDER BY recognized_at DESC,source_message_id LIMIT ?`, environment, app, chat, generation, kind, campaign, before, limit+1).Scan(&rows).Error
	if err != nil {
		return nil, false, err
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	return rows, more, nil
}
