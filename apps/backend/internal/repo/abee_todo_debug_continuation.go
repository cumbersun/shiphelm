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

// AbeeTodoDebugContinuation resumes one unreviewed final claim interrupted on
// the old implementation. It is not another grant cycle: source/claim/run
// counters and frozen receipts are never reset. The normal inference pipeline
// must reproduce PartialRunID before it may ask either expert or submit items.
// Registration only marks pending; the normal leased worker consumes it once.
type AbeeTodoDebugContinuation struct {
	AbeeTodoDebugRepair
	PartialRunID, PartialEvidenceDigest string
}

func (r *AbeeTodoThreadRepository) RegisterDebugContinuation(ctx context.Context, in AbeeTodoDebugContinuation) (*AbeeTodoResourceRetry, error) {
	if r == nil || r.db == nil || in.Environment != "test" || in.AppID == "" || !strings.HasPrefix(in.ChatID, "oc_") || !ordinarySafeRunID.MatchString(in.Campaign) || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(in.Fix) || !abeeTodoDigestPattern.MatchString(in.PartialEvidenceDigest) || in.Start.IsZero() || !in.Start.Before(time.Now()) || !time.Now().Before(in.End) || in.End.Sub(in.Start) > 120*time.Hour || len(in.SourceIDs) == 0 {
		return nil, fmt.Errorf("continuation requires exact live bounded test scope, deployed fix and frozen evidence")
	}
	for _, id := range []string{in.RunID, in.RetryID, in.PartialRunID} {
		if _, err := uuid.Parse(id); err != nil {
			return nil, err
		}
	}
	ids := map[string]bool{}
	for _, id := range in.SourceIDs {
		if !strings.HasPrefix(id, "om_") || ids[id] {
			return nil, fmt.Errorf("continuation sources must be unique original IDs")
		}
		ids[id] = true
	}
	raw, _ := json.Marshal(ids)
	var rows []AbeeTodoResourceRetry
	err := r.db.WithContext(ctx).Raw(`UPDATE lark_abee_group_todo_resource_retries q SET
 locked_until=NULL,next_retry_at=now(),updated_at=now(),
 failure_history=q.failure_history || jsonb_build_object('_test_debug_continuation',jsonb_build_object('partial_run',?::text,'fix',?::text,'at',clock_timestamp(),'attempt',q.attempt_count,'state','pending','sources',(SELECT jsonb_object_agg(key,true) FROM jsonb_each(q.failed_sources))))
 FROM lark_abee_group_todo_runs original,lark_abee_group_todo_runs partial
 WHERE q.id=?::uuid AND original.id=?::uuid AND partial.id=?::uuid
 AND q.environment='test' AND q.app_id=? AND q.chat_id=? AND q.run_kind='debug' AND q.debug_run_id=?
 AND q.window_start>=? AND q.window_end<=? AND now()<? AND q.window_end<=now()
 AND NOT EXISTS(SELECT 1 FROM jsonb_each_text(q.failed_sources) f WHERE f.value<>'TEST_REPAIR_GRANTED')
 AND q.status='PENDING' AND q.attempt_count=4 AND q.last_error_code='RETRY_BUDGET_EXHAUSTED'
 AND (q.locked_until IS NULL OR q.locked_until<=now())
 AND jsonb_exists(q.failure_history,'_test_debug_repair') AND NOT jsonb_exists(q.failure_history,'_test_debug_continuation')
 AND q.failure_history->'_test_debug_repair'->>'fix' <> ?
 AND (SELECT jsonb_object_agg(key,true) FROM jsonb_each(q.failed_sources))=?::jsonb
 AND (SELECT jsonb_object_agg(key,true) FROM jsonb_each(q.source_attempts))=?::jsonb
 AND NOT EXISTS(SELECT 1 FROM jsonb_each_text(q.source_attempts) a WHERE a.value::int<>4)
 AND original.environment=q.environment AND original.app_id=q.app_id AND original.chat_id=q.chat_id
 AND original.membership_generation=q.membership_generation AND original.run_kind=q.run_kind AND original.debug_run_id=q.debug_run_id
 AND original.window_start=q.window_start AND original.window_end=q.window_end
 AND original.inference_attempt_count=4 AND original.review_disposition='deferred' AND original.submitted_at IS NULL
 AND partial.environment=q.environment AND partial.app_id=q.app_id AND partial.chat_id=q.chat_id
 AND partial.membership_generation=q.membership_generation AND partial.run_kind=q.run_kind AND partial.debug_run_id=q.debug_run_id
 AND partial.window_start=q.window_start AND partial.window_end=q.window_end AND partial.contract_digest=original.contract_digest
 AND partial.evidence_digest=? AND partial.review_disposition IS NULL AND partial.submitted_at IS NULL
 AND partial.inference_attempt_count=1 AND partial.resource_partition->>'retry_attempt'='4'
 AND (SELECT jsonb_object_agg(value,true) FROM jsonb_array_elements_text(partial.resource_partition->'retry_source_handles'))=?::jsonb
 AND NOT EXISTS(SELECT 1 FROM lark_abee_group_todos i WHERE i.environment=q.environment AND i.app_id=q.app_id AND i.chat_id=q.chat_id AND jsonb_exists(q.failed_sources,i.source_message_id))
 RETURNING q.*`, in.PartialRunID, in.Fix, in.RetryID, in.RunID, in.PartialRunID, in.AppID, in.ChatID, in.Campaign, in.Start.UTC(), in.End.UTC(), in.End.UTC(), in.Fix, string(raw), string(raw), in.PartialEvidenceDigest, string(raw)).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	rows[0].MaxAttempts = 4
	rows[0].ClaimedSources = append(json.RawMessage(nil), rows[0].FailedSources...)
	return &rows[0], nil
}
