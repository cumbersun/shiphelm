package repo

import (
	"context"
	"fmt"
	"strings"
)

// ClaimDebugWindow recovers existing jobs only, without enqueueing a missed run.
// Both exhausted and claim queries use exactly the same frozen test scope.
func (r *abeeDailySummaryJobRepository) ClaimDebugWindow(ctx context.Context, scope AbeeDailySummaryJob, chatIDs []string, limit, leaseSeconds int) ([]AbeeDailySummaryJob, error) {
	if scope.Environment != "test" || scope.AppID == "" || scope.RunKind != "debug" || strings.TrimSpace(scope.DebugRunID) == "" || scope.WindowStart.IsZero() || !scope.WindowStart.Before(scope.WindowEnd) || len(chatIDs) == 0 || len(chatIDs) > 16 {
		return nil, fmt.Errorf("debug recovery requires exact test app, run, window and pinned chats")
	}
	seen := map[string]bool{}
	for _, id := range chatIDs {
		if !strings.HasPrefix(id, "oc_") || len(id) <= 3 || id != strings.TrimSpace(id) || seen[id] {
			return nil, fmt.Errorf("debug recovery has invalid or duplicate chat")
		}
		seen[id] = true
	}
	return r.claim(ctx, scope.DebugRunID, "", limit, leaseSeconds, &scope, chatIDs)
}

// ReleaseInterruptedClaim only releases an owned pre-send claim. An existing
// send intent requires reconciliation and must never be turned into a retry.
func (r *abeeDailySummaryJobRepository) ReleaseInterruptedClaim(ctx context.Context, j AbeeDailySummaryJob) (bool, error) {
	if r == nil || r.db == nil || validateClaimedAbeeDailySummaryJob(j) != nil {
		return false, fmt.Errorf("interrupted daily claim is invalid")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_jobs j SET status='RETRYABLE',interruption_count=interruption_count+1,available_at=now(),locked_until=NULL,last_error_code=CASE WHEN environment='test' AND run_kind='debug' AND left(last_error_code,12)='TEST_REPAIR_' THEN 'TEST_REPAIR_GRANTED' WHEN environment IN ('prod','test') AND run_kind='daily' AND last_error_code=? THEN last_error_code ELSE 'WORKER_INTERRUPTED' END,updated_at=now() WHERE j.id=?::uuid AND j.status='CLAIMED' AND j.attempt_count=? AND j.locked_until>now() AND NOT EXISTS(SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id)`, dailyReplayGeneration, j.ID, j.AttemptCount)
	if result.Error != nil {
		return false, fmt.Errorf("release interrupted daily claim: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}
