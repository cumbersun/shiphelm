package repo

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeDailyDirectoryReader interface {
	AbeeDailyPublishedCardReader
	RecentPublishedCards(context.Context, string, string, string, int) ([]AbeeDailyPublishedCard, error)
}

func NewAbeeDailyDirectoryReader(db *gorm.DB) AbeeDailyDirectoryReader {
	return &abeeDailySendIntentRepository{db: db}
}

// Bounded at SQL, including bodies: a directory request must not load a whole
// group's history or treat an uncertain intent as a published card.
func (r *abeeDailySendIntentRepository) RecentPublishedCards(ctx context.Context, env, app, chat string, limit int) ([]AbeeDailyPublishedCard, error) {
	if r == nil || r.db == nil || strings.TrimSpace(env) == "" || app == "" || chat == "" || limit < 1 || limit > 20 {
		return nil, fmt.Errorf("daily directory requires bounded scope")
	}
	var rows []struct {
		LocalDate                       time.Time
		RunKind                         string
		WindowStart, WindowEnd          time.Time
		SentAt                          *time.Time
		Content, ContentHash, MessageID string
	}
	err := r.db.WithContext(ctx).Raw(`SELECT j.local_date,j.run_kind,j.window_start,j.window_end,i.sent_at,i.content,i.content_hash,i.message_id
FROM lark_abee_daily_summary_send_intents i JOIN lark_abee_daily_summary_jobs j ON j.id=i.job_id
WHERE j.environment=? AND j.app_id=? AND j.chat_id=? AND i.chat_id=j.chat_id
AND j.status='SENT' AND i.status='SENT' AND i.message_id<>''
AND (j.run_kind='daily' OR (?='test' AND j.run_kind='debug'))
ORDER BY i.sent_at DESC NULLS LAST,i.message_id DESC LIMIT ?`, env, app, chat, env, limit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]AbeeDailyPublishedCard, 0, len(rows))
	for _, row := range rows {
		if row.Content == "" || fmt.Sprintf("%x", sha256.Sum256([]byte(row.Content))) != row.ContentHash {
			return nil, fmt.Errorf("daily directory frozen integrity mismatch")
		}
		out = append(out, AbeeDailyPublishedCard{LocalDate: row.LocalDate.Format(time.DateOnly), RunKind: row.RunKind, WindowStart: row.WindowStart, WindowEnd: row.WindowEnd, SentAt: row.SentAt, Content: row.Content, MessageID: row.MessageID})
	}
	return out, nil
}
