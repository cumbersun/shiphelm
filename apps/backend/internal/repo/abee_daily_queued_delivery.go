package repo

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeDailyQueuedDelivery struct {
	Attempt  int    `gorm:"column:delivery_attempt_count"`
	JobID    string `gorm:"column:job_id"`
	ChatID   string `gorm:"column:chat_id"`
	IntentID string `gorm:"column:intent_id"`
	Content  string `gorm:"column:content"`
}

// AbeeDailyQueuedDeliveryRepository keeps generation and Lark delivery in
// separate durable steps. A test-only debug campaign can use the same queue.
type AbeeDailyQueuedDeliveryRepository interface {
	Stage(context.Context, AbeeDailySummaryJob, string, []byte, time.Time) error
	Claim(context.Context) (*AbeeDailyQueuedDelivery, error)
	MarkSent(context.Context, string, string) error
}

type abeeDailyQueuedDeliveryRepository struct {
	requirementScope *abeeDailyRequirementDebugScope
	db               *gorm.DB
	environment      string
	appID            string
	chatID           string
	maxAgeMonths     int
	debugRunID       string
	debugRecurring   bool
	debugUntil       time.Time
	debugMode        bool
	ordinary         bool
	ordinaryAllChats bool
	formalAllChats   bool
	membershipMaxAge time.Duration
}

// NewAbeeDailyQueuedDebugDeliveryRepository is limited to one named test
// campaign, so ordinary short-window debug cards still send immediately.
func NewAbeeDailyQueuedDebugDeliveryRepository(db *gorm.DB, appID, runID string) AbeeDailyQueuedDeliveryRepository {
	return &abeeDailyQueuedDeliveryRepository{db: db, environment: "test", appID: strings.TrimSpace(appID), debugRunID: strings.TrimSpace(runID), debugMode: true}
}

func (r *abeeDailyQueuedDeliveryRepository) runKind() string {
	if r.debugMode {
		return "debug"
	}
	return "daily"
}

func NewAbeeDailyQueuedDeliveryRepository(db *gorm.DB, environment, appID, chatID string, maxAgeMonths ...int) AbeeDailyQueuedDeliveryRepository {
	r := &abeeDailyQueuedDeliveryRepository{db: db, environment: strings.TrimSpace(environment), appID: strings.TrimSpace(appID), chatID: strings.TrimSpace(chatID)}
	if len(maxAgeMonths) > 0 {
		r.maxAgeMonths = maxAgeMonths[0]
	}
	return r
}

func (r *abeeDailyQueuedDeliveryRepository) Stage(ctx context.Context, job AbeeDailySummaryJob, content string, snapshot []byte, deliverAt time.Time) error {
	if r == nil || r.db == nil || r.ordinary || (r.debugMode && r.debugRunID == "") || job.RunKind != r.runKind() || job.Environment != r.environment || job.AppID != r.appID ||
		(r.chatID != "" && job.ChatID != r.chatID) || validateClaimedAbeeDailySummaryJob(job) != nil ||
		strings.TrimSpace(content) == "" || deliverAt.IsZero() || validateAbeeDailySnapshot(snapshot) != nil ||
		(r.debugMode && (r.environment != "test" || job.DebugRunID != r.debugRunID)) {
		return fmt.Errorf("valid claimed daily job, card, snapshot and delivery time are required")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing AbeeDailySendIntent
		err := tx.Raw(`
INSERT INTO lark_abee_daily_summary_send_intents (job_id, chat_id, intent_id, content, content_hash)
VALUES (?::uuid, ?, ?, ?, ?)
ON CONFLICT (job_id) DO UPDATE SET job_id = EXCLUDED.job_id
RETURNING job_id::text, chat_id, intent_id, content, content_hash, status`,
			job.ID, job.ChatID, job.ID, content, hash).Scan(&existing).Error
		if err != nil {
			return fmt.Errorf("stage Abee daily card: %w", err)
		}
		if existing.ChatID != job.ChatID || existing.IntentID != job.ID || existing.Content != content || existing.ContentHash != hash || existing.Status != "PREPARED" {
			return fmt.Errorf("Abee daily card conflicts with existing send intent")
		}
		updated := tx.Exec(`
UPDATE lark_abee_daily_summary_jobs
SET status = 'READY_TO_SEND', phase = 'SENDING', state_snapshot = ?::jsonb,
    available_at = ?, locked_until = NULL, updated_at = now()
WHERE id = ?::uuid AND environment = ? AND app_id = ? AND run_kind = ?
  AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`,
			string(snapshot), deliverAt.UTC(), job.ID, r.environment, r.appID, r.runKind(), job.AttemptCount)
		if updated.Error != nil {
			return fmt.Errorf("release generated Abee daily card: %w", updated.Error)
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("Abee daily claim expired before staging card")
		}
		return nil
	})
}

// Claim reserves exactly one due card immediately before its Lark request.
// SEND_UNKNOWN is deliberately not retried automatically after an uncertain
// network outcome; the stable intent ID remains available for reconciliation.
func (r *abeeDailyQueuedDeliveryRepository) Claim(ctx context.Context) (*AbeeDailyQueuedDelivery, error) {
	if r == nil || r.db == nil || r.ordinary || r.environment == "" || r.appID == "" || (r.debugMode && r.debugRunID == "") {
		return nil, fmt.Errorf("Abee daily delivery repository requires database and scope")
	}
	var delivery AbeeDailyQueuedDelivery
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := `
SELECT j.id::text AS job_id, j.chat_id, i.intent_id, i.content
FROM lark_abee_daily_summary_jobs j
JOIN lark_abee_daily_summary_send_intents i ON i.job_id = j.id
WHERE j.environment = ? AND j.app_id = ? AND j.group_scope = 'auto_requirement'
  AND j.status = 'READY_TO_SEND' AND j.available_at <= now() AND i.status = 'PREPARED'`
		args := []any{r.environment, r.appID}
		if r.debugMode {
			if r.environment != "test" {
				return fmt.Errorf("queued debug delivery requires test environment")
			}
			query += " AND j.run_kind = 'debug' AND j.debug_run_id = ?"
			args = append(args, r.debugRunID)
		} else {
			query += " AND j.run_kind = 'daily'"
		}
		if r.chatID != "" {
			query += " AND j.chat_id = ?"
			args = append(args, r.chatID)
		}
		if r.maxAgeMonths > 0 {
			query += ` AND EXISTS (SELECT 1 FROM lark_chat_bindings active
			  WHERE active.chat_id = j.chat_id AND active.object_type = 'requirement'
			    AND active.bind_source = 'auto' AND active.deleted_at IS NULL)
			  AND (SELECT MIN(old.created_at) FROM lark_chat_bindings old
			       WHERE old.chat_id = j.chat_id AND old.object_type = 'requirement'
			         AND old.bind_source = 'auto') + make_interval(months => ?) >= now()`
			args = append(args, r.maxAgeMonths)
		}
		query += " ORDER BY j.available_at, j.created_at, j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED"
		result := tx.Raw(query, args...).Scan(&delivery)
		if result.Error != nil {
			return fmt.Errorf("claim Abee daily card: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return nil
		}
		intent := tx.Exec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SEND_UNKNOWN', updated_at = now() WHERE job_id = ?::uuid AND status = 'PREPARED'`, delivery.JobID)
		if intent.Error != nil {
			return fmt.Errorf("reserve Abee daily send intent: %w", intent.Error)
		}
		if intent.RowsAffected != 1 {
			return fmt.Errorf("Abee daily send intent is no longer prepared")
		}
		job := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SEND_UNKNOWN', updated_at = now() WHERE id = ?::uuid AND status = 'READY_TO_SEND'`, delivery.JobID)
		if job.Error != nil {
			return fmt.Errorf("reserve Abee daily card: %w", job.Error)
		}
		if job.RowsAffected != 1 {
			return fmt.Errorf("Abee daily card is no longer ready to send")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if delivery.JobID == "" {
		return nil, nil
	}
	return &delivery, nil
}

func (r *abeeDailyQueuedDeliveryRepository) MarkSent(ctx context.Context, jobID, messageID string) error {
	if r == nil || r.db == nil || r.environment == "" || r.appID == "" || strings.TrimSpace(jobID) == "" || strings.TrimSpace(messageID) == "" || (r.debugMode && (r.debugRunID == "" || r.environment != "test")) {
		return fmt.Errorf("Abee daily sent card requires database, job and message ids")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		intent := tx.Exec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT', message_id = ?, sent_at = now(), updated_at = now() WHERE job_id = ?::uuid AND status = 'SEND_UNKNOWN'`, messageID, jobID)
		if intent.Error != nil {
			return fmt.Errorf("mark Abee daily send intent sent: %w", intent.Error)
		}
		if intent.RowsAffected != 1 {
			return fmt.Errorf("Abee daily send intent is not awaiting confirmation")
		}
		query := `UPDATE lark_abee_daily_summary_jobs SET status = 'SENT', phase = 'DONE', updated_at = now() WHERE id = ?::uuid AND environment = ? AND app_id = ? AND run_kind = ? AND status = 'SEND_UNKNOWN'`
		args := []any{jobID, r.environment, r.appID, r.runKind()}
		if r.ordinary {
			if !r.validDraftRepo() {
				return fmt.Errorf("ordinary delivery scope invalid")
			}
			query += ` AND group_scope='unbound' AND chat_id=?`
			args = append(args, r.chatID)
			if r.debugRecurring {
				// Confirmation records an already attempted send, even if the
				// response arrived after the creation/publication deadline.
				query += ` AND debug_run_id=? || '-' || to_char(window_start AT TIME ZONE 'Asia/Taipei','YYYYMMDD-HH24MI')`
			} else {
				query += ` AND debug_run_id=?`
			}
			args = append(args, r.debugRunID)
		} else {
			query += ` AND group_scope='auto_requirement'`
			if r.chatID != "" {
				query += ` AND chat_id=?`
				args = append(args, r.chatID)
			}
			if r.debugMode {
				if r.debugRecurring {
					// Recurring drafts use a canonical per-window run ID. Persist
					// the receipt in that same scope, even after the send cutoff.
					query += ` AND debug_run_id=? || '-' || to_char(window_start AT TIME ZONE 'Asia/Taipei','YYYYMMDD-HH24MI')`
				} else {
					query += ` AND debug_run_id=?`
				}
				args = append(args, r.debugRunID)
			}
		}
		job := tx.Exec(query, args...)
		if job.Error != nil {
			return fmt.Errorf("finish queued Abee daily card: %w", job.Error)
		}
		if job.RowsAffected != 1 {
			return fmt.Errorf("Abee daily card is not awaiting confirmation")
		}
		return nil
	})
}

// NewAbeeDailyOrdinaryDeliveryRepository uses the same immutable send intent protocol,
// but only for one explicitly pinned unbound group and exact daily/debug mode.
func NewAbeeDailyOrdinaryDeliveryRepository(db *gorm.DB, environment, appID, chatID, debugRunID string, maxAge time.Duration) AbeeDailyQueuedDeliveryRepository {
	return &abeeDailyQueuedDeliveryRepository{db: db, environment: environment, appID: appID, chatID: chatID, ordinary: true, membershipMaxAge: maxAge, debugRunID: debugRunID, debugMode: debugRunID != ""}
}
