package repo

import (
	"context"
	"encoding/json"
	"fmt"
)

type AbeeDailyRegenerationRepository interface {
	RegenerateDraft(context.Context, AbeeDailyDraftClaim) error
}

const AbeeDailyRegenerationDeferred = "SOURCE_REGENERATION_DEFERRED"

// CanRegenerate is false once a rewrite was refused or its attempts ran out;
// the caller then publishes what the changed sources did not affect. Attempts
// lost to interruptions or granted replays do not use up rewrites.
func (c AbeeDailyDraftClaim) CanRegenerate() bool {
	return len(c.Draft.GenerationEvidence) > 0 && c.Job.LastErrorCode != AbeeDailyRegenerationDeferred &&
		c.Draft.RegenerationCount < maxAbeeDailySummaryAttempts-1 &&
		c.Job.AttemptCount-c.Job.InterruptionCount < maxAbeeDailySummaryAttempts
}

// Return only an unsent draft to the normal generation worker. Keep the old
// body, source check and original evidence, never reset a send intent or count.
func (r *abeeDailyQueuedDeliveryRepository) RegenerateDraft(ctx context.Context, c AbeeDailyDraftClaim) error {
	if !r.validDraftRepo() || c.LeaseID == "" || c.BodySourceCheck == nil || c.BodySourceCheck.Outcome != "changed" || len(c.Draft.GenerationEvidence) == 0 || validateDailyDeliveryDraft(c.Draft) != nil || c.Draft.RegenerationCount >= maxAbeeDailySummaryAttempts-1 {
		return fmt.Errorf("daily draft cannot be regenerated")
	}
	old, err := json.Marshal(c.Draft)
	if err != nil {
		return err
	}
	d := c.Draft
	d.RegenerationCount++
	d.RegenerationHistory = append(append([]AbeeDailyRegenerationRecord(nil), d.RegenerationHistory...), AbeeDailyRegenerationRecord{BaseCard: d.BaseCard, StateSnapshot: d.StateSnapshot, BodySources: d.BodySources, Check: c.BodySourceCheck})
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	scope, args := r.draftScope("j")
	a := []any{string(raw), c.Job.ID, c.LeaseID, string(old)}
	a = append(a, args...)
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_jobs j SET delivery_draft=?::jsonb,status='RETRYABLE',phase='COLLECTING',last_error_code='BODY_SOURCE_CHANGED',available_at=now(),delivery_lease_id=NULL,locked_until=NULL,updated_at=now()
 WHERE j.id=?::uuid AND j.delivery_lease_id=?::uuid AND j.delivery_draft=?::jsonb AND `+scope+` AND j.status='READY_TO_SEND' AND j.locked_until>now() AND j.attempt_count - j.interruption_count<4
 AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id AND i.status<>'PREPARED')`, a...)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("daily regeneration claim expired, exhausted or already sent")
	}
	return nil
}
