package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AbeeTodoDebugRepair is an explicit operator repair of a zero-intent test
// failure. It grants the existing resource worker one bounded recovery cycle;
// it never changes an immutable run, source, Task, or attempt counter.
type AbeeTodoDebugRepair struct {
	Environment, AppID, ChatID, Campaign, RetryID, RunID, Fix string
	Start, End                                                time.Time
	SourceIDs                                                 []string
}

func (r *AbeeTodoThreadRepository) GrantDebugRepair(ctx context.Context, in AbeeTodoDebugRepair) (bool, error) {
	if r == nil || r.db == nil || in.Environment != "test" || in.AppID == "" ||
		!strings.HasPrefix(in.ChatID, "oc_") || !ordinarySafeRunID.MatchString(in.Campaign) ||
		!regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(in.Fix) ||
		in.Start.IsZero() || !in.Start.Before(time.Now()) || !time.Now().Before(in.End) ||
		in.End.Sub(in.Start) > 120*time.Hour || len(in.SourceIDs) == 0 {
		return false, fmt.Errorf("repair requires exact live bounded test scope and verified fix")
	}
	if _, err := uuid.Parse(in.RetryID); err != nil {
		return false, err
	}
	if _, err := uuid.Parse(in.RunID); err != nil {
		return false, err
	}
	sources := map[string]string{}
	for _, id := range in.SourceIDs {
		if !strings.HasPrefix(id, "om_") || sources[id] != "" {
			return false, fmt.Errorf("repair sources must be exact unique original IDs")
		}
		sources[id] = AbeeTodoInferenceBudgetExhausted
	}
	raw, _ := json.Marshal(sources)
	// A permanent marker lives alongside (never replaces) the old failure
	// entries. Ordinary RecordResourceFailures cannot grant recovery; a second
	// operator invocation cannot refund this cycle or overwrite its audit.
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todo_resource_retries q
 SET failed_sources=(SELECT jsonb_object_agg(key,'TEST_REPAIR_GRANTED') FROM jsonb_each(q.failed_sources)),
 failure_history=q.failure_history || jsonb_build_object('_test_debug_repair',jsonb_build_object('run_id',?::text,'fix',?::text,'at',clock_timestamp())),
 last_error_code='TEST_REPAIR_GRANTED',next_retry_at=clock_timestamp(),updated_at=clock_timestamp()
 FROM lark_abee_group_todo_runs u
 WHERE q.id=?::uuid AND u.id=?::uuid
 AND q.environment='test' AND q.app_id=? AND q.chat_id=? AND q.run_kind='debug' AND q.debug_run_id=?
 AND q.window_start>=? AND q.window_end<=? AND q.window_end<=now() AND now()<?
 AND q.status='PENDING' AND q.attempt_count=0 AND (q.locked_until IS NULL OR q.locked_until<=now())
 AND q.failed_sources=?::jsonb AND NOT jsonb_exists(q.failure_history,'_test_debug_repair')
 AND NOT EXISTS(SELECT 1 FROM jsonb_each_text(q.source_attempts) a WHERE a.value::int<>0)
 AND u.environment=q.environment AND u.app_id=q.app_id AND u.chat_id=q.chat_id
 AND u.run_kind=q.run_kind AND u.debug_run_id=q.debug_run_id AND u.membership_generation=q.membership_generation
 AND u.window_start=q.window_start AND u.window_end=q.window_end
 AND u.review_disposition='deferred' AND u.submitted_at IS NULL AND u.inference_attempt_count=4
 AND NOT EXISTS(SELECT 1 FROM lark_abee_group_todos i WHERE i.environment=q.environment AND i.app_id=q.app_id AND i.chat_id=q.chat_id AND jsonb_exists(q.failed_sources,i.source_message_id))`,
		in.RunID, in.Fix, in.RetryID, in.RunID, in.AppID, in.ChatID, in.Campaign, in.Start.UTC(), in.End.UTC(), in.End.UTC(), string(raw))
	return result.RowsAffected == 1, result.Error
}
