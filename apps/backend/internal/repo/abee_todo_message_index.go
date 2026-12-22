package repo

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ObserveMessage records transport coordinates, never task decisions or text.
// TODO collection is independent of the optional daily feature and of bindings.
func (r *AbeeTodoThreadRepository) ObserveMessage(ctx context.Context, env, app, chat, message, sender string, created time.Time, maxAge time.Duration) error {
	if !r.validScope(env, app, chat, 1) || !strings.HasPrefix(message, "om_") || !strings.HasPrefix(sender, "ou_") || created.IsZero() || maxAge <= 0 || maxAge > time.Hour {
		return fmt.Errorf("TODO message observation requires exact user coordinates")
	}
	result := r.db.WithContext(ctx).Exec(`INSERT INTO lark_abee_daily_message_index
 (environment,app_id,chat_id,message_id,sender_open_id,created_at)
 SELECT m.environment,m.app_id,m.chat_id,?,?,? FROM lark_abee_group_memberships m
 JOIN lark_abee_group_membership_refreshes f USING(environment,app_id)
 WHERE m.environment=? AND m.app_id=? AND m.chat_id=? AND m.state='joined'
 AND m.joined_at<=? AND ?<=now()
 AND f.refreshed_at BETWEEN now()-(? * interval '1 second') AND now()
 ON CONFLICT(environment,app_id,chat_id,message_id) DO NOTHING`,
		message, sender, created.UTC(), env, app, chat, created.UTC(), created.UTC(), maxAge.Seconds())
	if result.Error != nil || result.RowsAffected > 0 {
		return result.Error
	}
	var stale bool
	if err := r.db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM lark_abee_group_memberships m
 WHERE m.environment=? AND m.app_id=? AND m.chat_id=? AND m.state='joined' AND m.joined_at<=?
 AND NOT EXISTS(SELECT 1 FROM lark_abee_daily_message_index i WHERE i.environment=m.environment AND i.app_id=m.app_id AND i.chat_id=m.chat_id AND i.message_id=?)
 AND NOT EXISTS(SELECT 1 FROM lark_abee_group_membership_refreshes f WHERE f.environment=m.environment AND f.app_id=m.app_id
 AND f.refreshed_at BETWEEN now()-(? * interval '1 second') AND now()))`, env, app, chat, created.UTC(), message, maxAge.Seconds()).Scan(&stale).Error; err != nil {
		return err
	}
	if stale {
		return fmt.Errorf("TODO message observation requires fresh membership")
	}
	return nil
}

func (r *AbeeTodoThreadRepository) WindowMessageIDs(ctx context.Context, env, app, chat string, start, end time.Time) ([]string, error) {
	if !r.validScope(env, app, chat, 1) || start.IsZero() || !start.Before(end) {
		return nil, fmt.Errorf("TODO message coordinates require an exact window")
	}
	var ids []string
	err := r.db.WithContext(ctx).Raw(`SELECT message_id FROM lark_abee_daily_message_index
 WHERE environment=? AND app_id=? AND chat_id=? AND created_at>=? AND created_at<?
 ORDER BY created_at,message_id`, env, app, chat, start.UTC(), end.UTC()).Scan(&ids).Error
	return ids, err
}

// A late transport event is new evidence, not permission to reset an old run.
// Enqueue only coordinates absent from every complete receipt and from every
// prior retry record. The ordinary bounded retry worker reads and reviews them.
func (r *AbeeTodoThreadRepository) QueueLateMessageCoordinates(ctx context.Context, env, app, kind, campaign string, chats []string, maxAge time.Duration) error {
	if r == nil || r.db == nil || env == "" || app == "" || len(chats) == 0 || maxAge <= 0 || maxAge > time.Hour ||
		(kind != "daily" && kind != "debug") || (kind == "debug") != (campaign != "") || (kind == "debug" && env != "test") {
		return fmt.Errorf("late TODO discovery requires the active exact runtime scope")
	}
	var rows []struct {
		AbeeTodoResourceRetry
		MessageID string
	}
	err := r.db.WithContext(ctx).Raw(`SELECT DISTINCT r.environment,r.app_id,r.chat_id,r.membership_generation,
 r.run_kind,r.debug_run_id,r.window_start,r.window_end,m.message_id
 FROM lark_abee_group_todo_runs r
 JOIN lark_abee_daily_message_index m ON m.environment=r.environment AND m.app_id=r.app_id AND m.chat_id=r.chat_id
 AND m.created_at>=r.window_start AND m.created_at<r.window_end
 JOIN lark_abee_group_memberships g ON g.environment=r.environment AND g.app_id=r.app_id AND g.chat_id=r.chat_id
 AND g.state='joined' AND g.generation=r.membership_generation AND g.joined_at<=r.window_start
 JOIN lark_abee_group_membership_refreshes f ON f.environment=g.environment AND f.app_id=g.app_id
 WHERE r.environment=? AND r.app_id=? AND r.run_kind=? AND r.debug_run_id=? AND r.chat_id IN ?
 AND f.refreshed_at BETWEEN now()-(? * interval '1 second') AND now() AND r.window_end<=now()
 AND r.source_edit_message_id='' AND r.reviewed_at IS NOT NULL AND r.review_digest IS NOT NULL
 AND (r.resource_partition->>'coordinate_index_version'='1' OR m.observed_at>r.reviewed_at)
 AND (r.review_disposition IN ('no_todo','deferred') OR (r.review_disposition='ready' AND r.submitted_at IS NOT NULL))
 AND coalesce(r.resource_partition->'retry_source_handles','[]'::jsonb)='[]'::jsonb
 AND coalesce(r.resource_partition->'read_only_source_handles','[]'::jsonb)='[]'::jsonb
 AND NOT EXISTS(SELECT 1 FROM lark_abee_group_todo_runs seen WHERE seen.environment=r.environment AND seen.app_id=r.app_id
 AND seen.chat_id=r.chat_id AND seen.membership_generation=r.membership_generation AND seen.run_kind=r.run_kind AND seen.debug_run_id=r.debug_run_id
 AND seen.window_start=r.window_start AND seen.window_end=r.window_end AND jsonb_exists(seen.resource_partition->'collected_source_handles',m.message_id))
 AND NOT EXISTS(SELECT 1 FROM lark_abee_group_todo_resource_retries q WHERE q.environment=r.environment AND q.app_id=r.app_id
 AND q.chat_id=r.chat_id AND q.membership_generation=r.membership_generation AND q.run_kind=r.run_kind AND q.debug_run_id=r.debug_run_id
 AND q.window_start=r.window_start AND q.window_end=r.window_end
 AND (jsonb_exists(q.failed_sources,m.message_id) OR jsonb_exists(q.source_attempts,m.message_id) OR jsonb_exists(q.failure_history,m.message_id)))
 AND NOT EXISTS(SELECT 1 FROM lark_abee_group_todos i WHERE i.environment=r.environment AND i.app_id=r.app_id
 AND i.chat_id=r.chat_id AND i.membership_generation=r.membership_generation AND i.source_message_id=m.message_id)
 AND NOT EXISTS(SELECT 1 FROM lark_abee_group_todo_edits e WHERE e.environment=r.environment AND e.app_id=r.app_id
 AND e.chat_id=r.chat_id AND e.membership_generation=r.membership_generation
 AND (e.source_message_id=m.message_id OR e.supplement_parameters->>'SourceMessageID'=m.message_id
 OR (e.mutation_kind='supplement' AND e.supplement_parameters IS NULL AND e.status='PATCH_UNKNOWN')))
 ORDER BY r.window_start,m.message_id LIMIT 100`, env, app, kind, campaign, chats, maxAge.Seconds()).Scan(&rows).Error
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := r.RecordResourceFailures(ctx, row.AbeeTodoResourceRetry, map[string]string{row.MessageID: "LATE_SOURCE_OBSERVED"}); err != nil {
			return err
		}
	}
	return nil
}
