package repo

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeDailySendIntent struct {
	JobID       string
	ChatID      string
	IntentID    string
	Content     string
	ContentHash string
	Status      string
	MessageID   string
}

type AbeeDailySendIntentRepository interface {
	Prepare(context.Context, AbeeDailySendIntent) (AbeeDailySendIntent, error)
	MarkUnknown(context.Context, string) error
	MarkSent(context.Context, string, string) error
	PublishedCard(context.Context, string, string, string, time.Time) (string, bool, error)
}

type AbeeDailyPublishedCard struct {
	SentAt      *time.Time
	LocalDate   string
	RunKind     string
	WindowStart time.Time
	WindowEnd   time.Time
	Content     string
	MessageID   string
}

type AbeeDailyPublishedCardReader interface {
	PublishedCards(context.Context, string, string, string, string, string, *AbeeDailyTimeRange) ([]AbeeDailyPublishedCard, error)
	ProcessingOutcomes(context.Context, string, string, string, string, string, time.Time, *AbeeDailyTimeRange) ([]AbeeDailyProcessingOutcome, error)
}

type AbeeDailyTimeRange struct {
	Start time.Time
	End   time.Time
}

type AbeeDailyProcessingOutcome struct {
	LocalDate   string
	RunKind     string
	WindowStart time.Time
	WindowEnd   time.Time
	Status      string
	Reason      string
	Count       int
}

func NewAbeeDailyPublishedCardReader(db *gorm.DB) AbeeDailyPublishedCardReader {
	return &abeeDailySendIntentRepository{db: db}
}

// PublishedCards returns sent cards in one group. Test-window cards are visible
// only in the test environment; uncertain sends are never returned.
func (r *abeeDailySendIntentRepository) PublishedCards(ctx context.Context, environment, appID, chatID, startDate, endDate string, exact *AbeeDailyTimeRange) ([]AbeeDailyPublishedCard, error) {
	start, startErr := time.Parse("2006-01-02", startDate)
	end, endErr := time.Parse("2006-01-02", endDate)
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || startErr != nil || endErr != nil || end.Before(start) || end.Sub(start) > 31*24*time.Hour {
		return nil, fmt.Errorf("Abee daily published cards require complete scope and a range of at most 32 days")
	}
	var rows []struct {
		SentAt      *time.Time `gorm:"column:sent_at"`
		LocalDate   time.Time  `gorm:"column:local_date"`
		RunKind     string     `gorm:"column:run_kind"`
		WindowStart time.Time  `gorm:"column:window_start"`
		WindowEnd   time.Time  `gorm:"column:window_end"`
		Content     string     `gorm:"column:content"`
		MessageID   string     `gorm:"column:message_id"`
	}
	query := `
SELECT j.local_date, j.run_kind, j.window_start, j.window_end, i.content, i.message_id, i.sent_at
FROM lark_abee_daily_summary_send_intents i
JOIN lark_abee_daily_summary_jobs j ON j.id = i.job_id
WHERE (j.run_kind = 'daily' OR (? = 'test' AND j.run_kind = 'debug')) AND i.status = 'SENT'
  AND j.environment = ? AND j.app_id = ? AND j.chat_id = ?
  AND j.local_date >= ?::date AND j.local_date <= ?::date`
	args := []any{strings.TrimSpace(environment), strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID), startDate, endDate}
	if exact != nil {
		query += " AND j.window_start >= ? AND j.window_end <= ?"
		args = append(args, exact.Start, exact.End)
	}
	query += " ORDER BY i.sent_at DESC NULLS LAST, i.message_id DESC"
	err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("read Abee daily published cards: %w", err)
	}
	out := make([]AbeeDailyPublishedCard, 0, len(rows))
	for _, row := range rows {
		out = append(out, AbeeDailyPublishedCard{SentAt: row.SentAt, LocalDate: row.LocalDate.Format("2006-01-02"), RunKind: row.RunKind, WindowStart: row.WindowStart, WindowEnd: row.WindowEnd, Content: row.Content, MessageID: row.MessageID})
	}
	return out, nil
}

// ProcessingOutcomes returns daily aggregates or individual windows for an exact
// time range, never raw group messages or credentials.
// Historical NO_CHANGE rows with no persisted reason are left unknown.
func (r *abeeDailySendIntentRepository) ProcessingOutcomes(ctx context.Context, environment, appID, chatID, startDate, endDate string, before time.Time, exact *AbeeDailyTimeRange) ([]AbeeDailyProcessingOutcome, error) {
	start, startErr := time.Parse("2006-01-02", startDate)
	end, endErr := time.Parse("2006-01-02", endDate)
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || before.IsZero() || startErr != nil || endErr != nil || end.Before(start) || end.Sub(start) > 31*24*time.Hour {
		return nil, fmt.Errorf("Abee daily processing outcomes require complete scope and a range of at most 32 days")
	}
	var rows []struct {
		LocalDate   time.Time `gorm:"column:local_date"`
		RunKind     string    `gorm:"column:run_kind"`
		WindowStart time.Time `gorm:"column:window_start"`
		WindowEnd   time.Time `gorm:"column:window_end"`
		Status      string    `gorm:"column:status"`
		Reason      string    `gorm:"column:reason"`
		Count       int       `gorm:"column:count"`
	}
	selectClause := `SELECT local_date, run_kind, min(window_start) AS window_start, max(window_end) AS window_end,
       status, CASE WHEN status = 'NO_CHANGE' THEN no_publish_reason ELSE '' END AS reason,
       count(*)::integer AS count`
	if exact != nil {
		selectClause = `SELECT local_date, run_kind, window_start, window_end,
       status, CASE WHEN status = 'NO_CHANGE' THEN no_publish_reason ELSE '' END AS reason,
       1 AS count`
	}
	query := selectClause + `
FROM lark_abee_daily_summary_jobs
WHERE (run_kind = 'daily' OR (? = 'test' AND run_kind = 'debug'))
  AND environment = ? AND app_id = ? AND chat_id = ?
  AND local_date >= ?::date AND local_date <= ?::date AND window_end <= ?
  AND status <> 'SENT'`
	args := []any{strings.TrimSpace(environment), strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID), startDate, endDate, before}
	if exact != nil {
		query += " AND window_start >= ? AND window_end <= ?"
		args = append(args, exact.Start, exact.End)
	} else {
		query += " GROUP BY local_date, run_kind, status, CASE WHEN status = 'NO_CHANGE' THEN no_publish_reason ELSE '' END"
	}
	query += " ORDER BY local_date, run_kind, window_start"
	err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("read Abee daily processing outcomes: %w", err)
	}
	out := make([]AbeeDailyProcessingOutcome, 0, len(rows))
	for _, row := range rows {
		out = append(out, AbeeDailyProcessingOutcome{LocalDate: row.LocalDate.Format("2006-01-02"), RunKind: row.RunKind, WindowStart: row.WindowStart, WindowEnd: row.WindowEnd, Status: row.Status, Reason: row.Reason, Count: row.Count})
	}
	return out, nil
}

// PublishedCard reads only the exact card already sent to the same group for
// one official local day. Debug runs and uncertain sends cannot become context.
func (r *abeeDailySendIntentRepository) PublishedCard(ctx context.Context, environment, appID, chatID string, localDate time.Time) (string, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || localDate.IsZero() {
		return "", false, fmt.Errorf("Abee daily published card requires database and complete scope")
	}
	var row struct {
		Content string `gorm:"column:content"`
	}
	result := r.db.WithContext(ctx).Raw(`
SELECT i.content
FROM lark_abee_daily_summary_send_intents i
JOIN lark_abee_daily_summary_jobs j ON j.id = i.job_id
WHERE i.status = 'SENT' AND j.run_kind = 'daily'
  AND j.environment = ? AND j.app_id = ? AND j.chat_id = ? AND j.local_date = ?::date
LIMIT 1`, strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID), localDate.Format("2006-01-02")).Scan(&row)
	if result.Error != nil {
		return "", false, fmt.Errorf("read Abee daily published card: %w", result.Error)
	}
	return row.Content, result.RowsAffected == 1 && row.Content != "", nil
}

type abeeDailySendIntentRepository struct{ db *gorm.DB }

func NewAbeeDailySendIntentRepository(db *gorm.DB) AbeeDailySendIntentRepository {
	return &abeeDailySendIntentRepository{db: db}
}

func (r *abeeDailySendIntentRepository) Prepare(ctx context.Context, intent AbeeDailySendIntent) (AbeeDailySendIntent, error) {
	if r == nil || r.db == nil || strings.TrimSpace(intent.JobID) == "" || strings.TrimSpace(intent.ChatID) == "" || strings.TrimSpace(intent.IntentID) == "" || strings.TrimSpace(intent.Content) == "" {
		return AbeeDailySendIntent{}, fmt.Errorf("Abee daily send intent requires database and complete payload")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(intent.Content)))
	var row AbeeDailySendIntent
	row.JobID, row.ChatID, row.IntentID, row.Content, row.ContentHash = intent.JobID, intent.ChatID, intent.IntentID, intent.Content, hash
	err := r.db.WithContext(ctx).Raw(`
INSERT INTO lark_abee_daily_summary_send_intents (job_id, chat_id, intent_id, content, content_hash)
VALUES (?::uuid, ?, ?, ?, ?)
ON CONFLICT (job_id) DO UPDATE SET job_id = EXCLUDED.job_id
RETURNING job_id::text, chat_id, intent_id, content, content_hash, status, COALESCE(message_id, '') AS message_id`,
		intent.JobID, intent.ChatID, intent.IntentID, intent.Content, hash).Scan(&row).Error
	if err != nil {
		return AbeeDailySendIntent{}, fmt.Errorf("prepare Abee daily send intent: %w", err)
	}
	if row.ChatID != intent.ChatID || row.IntentID != intent.IntentID || row.ContentHash != hash || row.Content != intent.Content {
		return AbeeDailySendIntent{}, fmt.Errorf("Abee daily send intent conflicts with previously prepared payload")
	}
	return row, nil
}

func (r *abeeDailySendIntentRepository) MarkUnknown(ctx context.Context, jobID string) error {
	if r == nil || r.db == nil || strings.TrimSpace(jobID) == "" {
		return fmt.Errorf("Abee daily send intent repository and job id are required")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SEND_UNKNOWN', updated_at = now() WHERE job_id = ?::uuid AND status = 'PREPARED'`, strings.TrimSpace(jobID))
	if result.Error != nil {
		return fmt.Errorf("mark Abee daily send unknown: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("Abee daily send intent is not prepared")
	}
	return nil
}

func (r *abeeDailySendIntentRepository) MarkSent(ctx context.Context, jobID, messageID string) error {
	if r == nil || r.db == nil || strings.TrimSpace(jobID) == "" || strings.TrimSpace(messageID) == "" {
		return fmt.Errorf("Abee daily send intent, job id and message id are required")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT', message_id = ?, sent_at = now(), updated_at = now() WHERE job_id = ?::uuid AND status IN ('PREPARED', 'SEND_UNKNOWN')`, strings.TrimSpace(messageID), strings.TrimSpace(jobID))
	if result.Error != nil {
		return fmt.Errorf("mark Abee daily send sent: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("Abee daily send intent cannot be marked sent")
	}
	return nil
}
