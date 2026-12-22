package repo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// abeeDailyWithheldNotice identifies only the cards sent in place of a summary
// because the original messages could not be read again.
const abeeDailyWithheldNotice = "发送前未能完整核实原讨论消息"

type AbeeDailyWithheldCard struct {
	Job       AbeeDailySummaryJob
	Draft     AbeeDailyDeliveryDraft
	MessageID string
	Content   string
}

type AbeeDailyCardRepairRepository interface {
	ListWithheldCards(ctx context.Context, date time.Time, chatIDs []string, limit int) ([]AbeeDailyWithheldCard, error)
	RecordRepairedCard(ctx context.Context, card AbeeDailyWithheldCard, content, messageID string) error
}

type abeeDailyCardRepairRepository struct {
	db                 *gorm.DB
	environment, appID string
}

func NewAbeeDailyCardRepairRepository(db *gorm.DB, environment, appID string) AbeeDailyCardRepairRepository {
	return &abeeDailyCardRepairRepository{db: db, environment: environment, appID: appID}
}

func (r *abeeDailyCardRepairRepository) ListWithheldCards(ctx context.Context, date time.Time, chatIDs []string, limit int) ([]AbeeDailyWithheldCard, error) {
	if r == nil || r.db == nil || r.environment == "" || r.appID == "" || date.IsZero() || limit < 1 || limit > 500 {
		return nil, fmt.Errorf("daily card repair requires exact scope")
	}
	query := `SELECT j.*, i.content AS sent_content, i.message_id AS sent_message_id
FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id AND i.chat_id=j.chat_id
WHERE j.environment=? AND j.app_id=? AND j.run_kind='daily' AND j.local_date=?::date AND j.status='SENT' AND i.status='SENT'
 AND j.delivery_draft->'source_check'->>'outcome'='unverified' AND position(? in i.content)>0`
	args := []any{r.environment, r.appID, date.Format(time.DateOnly), abeeDailyWithheldNotice}
	if len(chatIDs) > 0 {
		query += ` AND j.chat_id IN ?`
		args = append(args, chatIDs)
	}
	args = append(args, limit)
	var rows []struct {
		AbeeDailySummaryJob
		SentContent   string `gorm:"column:sent_content"`
		SentMessageID string `gorm:"column:sent_message_id"`
	}
	if err := r.db.WithContext(ctx).Raw(query+` ORDER BY j.id LIMIT ?`, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	cards := make([]AbeeDailyWithheldCard, 0, len(rows))
	for _, row := range rows {
		card := AbeeDailyWithheldCard{Job: row.AbeeDailySummaryJob, MessageID: row.SentMessageID, Content: row.SentContent}
		if json.Unmarshal(row.DeliveryDraft, &card.Draft) != nil || validateDailyDeliveryDraft(card.Draft) != nil {
			continue
		}
		cards = append(cards, card)
	}
	return cards, nil
}

// RecordRepairedCard keeps the stored card, message and published state equal to
// what the group now sees. It never touches a card that changed meanwhile.
func (r *abeeDailyCardRepairRepository) RecordRepairedCard(ctx context.Context, card AbeeDailyWithheldCard, content, messageID string) error {
	if r == nil || r.db == nil || !json.Valid([]byte(content)) || messageID == "" || validateAbeeDailySnapshot(card.Draft.StateSnapshot) != nil {
		return fmt.Errorf("invalid repaired daily card")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(`UPDATE lark_abee_daily_summary_send_intents SET content=?, content_hash=?, message_id=?, updated_at=now() WHERE job_id=?::uuid AND chat_id=? AND status='SENT' AND message_id=? AND content=?`,
			content, fmt.Sprintf("%x", sha256.Sum256([]byte(content))), messageID, card.Job.ID, card.Job.ChatID, card.MessageID, card.Content)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("daily card changed before repair was recorded")
		}
		return tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET state_snapshot=?::jsonb, updated_at=now() WHERE id=?::uuid AND environment=? AND app_id=? AND status='SENT'`,
			string(card.Draft.StateSnapshot), card.Job.ID, r.environment, r.appID).Error
	})
}
