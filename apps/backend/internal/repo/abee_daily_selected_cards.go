package repo

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeDailySelectedCardReader interface {
	SelectedPublishedCards(context.Context, string, string, string, []string) ([]AbeeDailyPublishedCard, error)
}

func NewAbeeDailySelectedCardReader(db *gorm.DB) AbeeDailySelectedCardReader {
	return &abeeDailySendIntentRepository{db: db}
}

// Exact IDs are a selection, never authority. The caller must freshly validate
// the question's author and group. UNKNOWN and other environments stay hidden.
func (r *abeeDailySendIntentRepository) SelectedPublishedCards(ctx context.Context, environment, app, chat string, ids []string) ([]AbeeDailyPublishedCard, error) {
	if r == nil || r.db == nil || environment == "" || app == "" || chat == "" || len(ids) == 0 || len(ids) > 20 {
		return nil, fmt.Errorf("selected cards require bounded exact group scope")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || strings.TrimSpace(id) != id || len(id) > 128 || seen[id] {
			return nil, fmt.Errorf("invalid selected card identity")
		}
		seen[id] = true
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
AND (j.run_kind='daily' OR (?='test' AND j.run_kind='debug'))
AND j.status='SENT' AND i.status='SENT' AND i.message_id IN ? LIMIT 21`, environment, app, chat, environment, ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]AbeeDailyPublishedCard, 0, len(rows))
	for _, row := range rows {
		if row.Content == "" || fmt.Sprintf("%x", sha256.Sum256([]byte(row.Content))) != row.ContentHash {
			return nil, fmt.Errorf("published card snapshot integrity mismatch")
		}
		out = append(out, AbeeDailyPublishedCard{LocalDate: row.LocalDate.Format(time.DateOnly), RunKind: row.RunKind, WindowStart: row.WindowStart, WindowEnd: row.WindowEnd, SentAt: row.SentAt, Content: row.Content, MessageID: row.MessageID})
	}
	return out, nil
}
