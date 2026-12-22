package repo

import (
	"context"
	"crypto/sha256"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
)

// AbeeDailyUnknownReceipt is the immutable send material, not a regenerated card.
type AbeeDailyUnknownReceipt struct {
	JobID       string
	Environment string
	AppID       string
	ChatID      string
	Content     string
	ContentHash string
	AttemptedAt time.Time
}

type AbeeDailyUnknownReceiptRepository interface {
	LoadUnknown(context.Context, string, string, string, string) (AbeeDailyUnknownReceipt, error)
	ConfirmUnknown(context.Context, AbeeDailyUnknownReceipt, string, time.Time) error
}
type abeeDailyUnknownReceiptRepository struct{ db *gorm.DB }

type AbeeDailyUnknownScanScope struct {
	Environment string
	AppID       string
	Campaign    string
	Start       time.Time
	End         time.Time
}
type AbeeDailyUnknownCandidate struct {
	JobID  string
	ChatID string
}
type AbeeDailyUnknownReceiptScanner interface {
	AbeeDailyUnknownReceiptRepository
	ListUnknownCandidates(context.Context, AbeeDailyUnknownScanScope, string, int) ([]AbeeDailyUnknownCandidate, error)
}

func NewAbeeDailyUnknownReceiptRepository(db *gorm.DB) AbeeDailyUnknownReceiptScanner {
	return &abeeDailyUnknownReceiptRepository{db: db}
}

func (r *abeeDailyUnknownReceiptRepository) ListUnknownCandidates(ctx context.Context, s AbeeDailyUnknownScanScope, after string, limit int) ([]AbeeDailyUnknownCandidate, error) {
	if r == nil || r.db == nil || s.Environment != "test" || strings.TrimSpace(s.AppID) == "" || s.AppID != strings.TrimSpace(s.AppID) || !ordinarySafeRunID.MatchString(s.Campaign) || len(s.Campaign) > 96 || s.Start.IsZero() || !s.Start.Before(s.End) || s.End.Sub(s.Start) > 120*time.Hour || limit < 1 || limit > 100 || len(after) > 36 {
		return nil, fmt.Errorf("unknown receipt scan requires bounded canonical test campaign")
	}
	var rows []AbeeDailyUnknownCandidate
	err := r.db.WithContext(ctx).Raw(`SELECT j.id::text AS job_id,j.chat_id
FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id AND i.chat_id=j.chat_id
WHERE j.environment=? AND j.app_id=? AND j.run_kind='debug'
AND j.debug_run_id=? || '-' || to_char(j.window_start AT TIME ZONE 'Asia/Taipei','YYYYMMDD-HH24MI')
AND j.window_start>=? AND j.window_end<=? AND j.status='SEND_UNKNOWN'
AND i.status='SEND_UNKNOWN' AND i.message_id IS NULL AND i.updated_at<=now()-interval '2 minutes'
AND j.id::text>? ORDER BY j.id::text LIMIT ?`, s.Environment, s.AppID, s.Campaign, s.Start.UTC(), s.End.UTC(), after, limit).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list unresolved daily receipts: %w", err)
	}
	return rows, nil
}
func (r *abeeDailyUnknownReceiptRepository) LoadUnknown(ctx context.Context, id, env, app, chat string) (AbeeDailyUnknownReceipt, error) {
	var out AbeeDailyUnknownReceipt
	if r == nil || r.db == nil || strings.TrimSpace(id) == "" || strings.TrimSpace(env) == "" || strings.TrimSpace(app) == "" || strings.TrimSpace(chat) == "" {
		return out, fmt.Errorf("unknown receipt requires exact job/environment/app/chat")
	}
	q := r.db.WithContext(ctx).Raw(`SELECT j.id::text AS job_id,j.environment,j.app_id,j.chat_id,i.content,i.content_hash,i.updated_at AS attempted_at
 FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id
 WHERE j.id=?::uuid AND j.environment=? AND j.app_id=? AND j.chat_id=? AND i.chat_id=j.chat_id
 AND j.status='SEND_UNKNOWN' AND i.status='SEND_UNKNOWN' AND i.message_id IS NULL`, id, env, app, chat).Scan(&out)
	if q.Error != nil {
		return out, q.Error
	}
	if q.RowsAffected != 1 {
		return out, fmt.Errorf("no unresolved daily receipt in exact scope")
	}
	if out.ContentHash != fmt.Sprintf("%x", sha256.Sum256([]byte(out.Content))) {
		return AbeeDailyUnknownReceipt{}, fmt.Errorf("frozen daily content hash mismatch")
	}
	return out, nil
}

// ConfirmUnknown only accepts the exact immutable material previously read.
// No candidate absence can reset an intent or make it eligible for resending.
func (r *abeeDailyUnknownReceiptRepository) ConfirmUnknown(ctx context.Context, expected AbeeDailyUnknownReceipt, mid string, sentAt time.Time) error {
	if r == nil || r.db == nil || strings.TrimSpace(mid) == "" || sentAt.IsZero() || expected.AttemptedAt.IsZero() || sentAt.Before(expected.AttemptedAt.Truncate(time.Millisecond)) || !sentAt.Before(expected.AttemptedAt.Truncate(time.Second).Add(2*time.Minute)) || sentAt.After(time.Now().Add(time.Second)) {
		return fmt.Errorf("confirmed remote message required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, expected.AppID+":"+mid).Error; err != nil {
			return err
		}
		var n int64
		if err := tx.Table("lark_abee_daily_summary_send_intents").Where("message_id=? AND job_id<>?::uuid", mid, expected.JobID).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("remote message already confirms another job")
		}
		var locked string
		if err := tx.Raw(`SELECT id::text FROM lark_abee_daily_summary_jobs WHERE id=?::uuid FOR UPDATE`, expected.JobID).Scan(&locked).Error; err != nil {
			return err
		}
		current, err := (&abeeDailyUnknownReceiptRepository{db: tx}).LoadUnknown(ctx, expected.JobID, expected.Environment, expected.AppID, expected.ChatID)
		if err != nil {
			return err
		}
		if current.Content != expected.Content || current.ContentHash != expected.ContentHash || !current.AttemptedAt.Equal(expected.AttemptedAt) {
			return fmt.Errorf("unknown receipt changed during reconciliation")
		}
		q := tx.Exec(`UPDATE lark_abee_daily_summary_send_intents SET status='SENT',message_id=?,sent_at=?,updated_at=now() WHERE job_id=?::uuid AND status='SEND_UNKNOWN' AND content_hash=? AND updated_at=?`, mid, sentAt.UTC(), current.JobID, current.ContentHash, current.AttemptedAt)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return fmt.Errorf("unknown receipt confirmation raced")
		}
		q = tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='SENT',phase='DONE',updated_at=now() WHERE id=?::uuid AND status='SEND_UNKNOWN'`, current.JobID)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return fmt.Errorf("unknown job confirmation raced")
		}
		return nil
	})
}
