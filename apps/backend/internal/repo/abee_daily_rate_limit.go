package repo

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"time"
)

// Only the caller holding a structured, explicit refusal may release this send.
// Retry rechecks the stored draft's current source, membership and task state.
type AbeeDailyRejectedSendRepository interface {
	RetryRejectedSend(context.Context, AbeeDailyQueuedDelivery, time.Time) error
}

func (r *abeeDailyQueuedDeliveryRepository) RetryRejectedSend(ctx context.Context, c AbeeDailyQueuedDelivery, due time.Time) error {
	if !r.validDraftRepo() || c.Attempt < 1 || c.JobID == "" || c.IntentID != c.JobID || c.Content == "" || !due.After(time.Now()) {
		return fmt.Errorf("exact refused send and future backoff required")
	}
	scope, args := r.draftScope("j")
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		a := []any{c.JobID, c.ChatID, c.Attempt}
		a = append(a, args...)
		var id string
		res := tx.Raw(`SELECT j.id::text FROM lark_abee_daily_summary_jobs j WHERE j.id=?::uuid AND j.chat_id=? AND j.delivery_attempt_count=? AND `+scope+` AND j.status='SEND_UNKNOWN' AND j.delivery_draft IS NOT NULL FOR UPDATE OF j`, a...).Scan(&id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("refusal no longer owns send attempt")
		}
		res = tx.Exec(`UPDATE lark_abee_daily_summary_send_intents SET status='PREPARED',updated_at=now() WHERE job_id=?::uuid AND intent_id=? AND chat_id=? AND content=? AND status='SEND_UNKNOWN' AND coalesce(message_id,'')=''`, c.JobID, c.IntentID, c.ChatID, c.Content)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("refusal conflicts with send intent")
		}
		return tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='READY_TO_SEND', last_error_code='LARK_RATE_LIMITED', available_at=?, locked_until=NULL, delivery_lease_id=NULL, updated_at=now() WHERE id=?::uuid`, due.UTC(), c.JobID).Error
	})
}
