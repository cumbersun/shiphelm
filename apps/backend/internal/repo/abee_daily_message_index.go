package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeDailyMessageIndex interface {
	Observe(context.Context, string, string, string, string, string, time.Time) error
	ObserveRecall(context.Context, string, string, string, string, time.Time) error
}

func (r *abeeDailyMessageIndex) ObserveRecall(ctx context.Context, environment, appID, chatID, messageID string, recalled time.Time) error {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || strings.TrimSpace(messageID) == "" || recalled.IsZero() {
		return fmt.Errorf("Abee daily recall index requires database and complete source identity")
	}
	predicate, err := r.bindingPredicate(environment, appID, recalled)
	if err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Exec(`
INSERT INTO lark_abee_daily_message_events (environment, app_id, chat_id, message_id, event_type, event_at)
SELECT ?, ?, ?, ?, 'recalled', ?
FROM lark_chat_bindings
WHERE chat_id = ? AND object_type = 'requirement'
  AND `+predicate+` AND deleted_at IS NULL
LIMIT 1
ON CONFLICT (environment, app_id, chat_id, message_id, event_type) DO NOTHING`,
		strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID),
		strings.TrimSpace(messageID), recalled.UTC(), strings.TrimSpace(chatID))
	if result.Error != nil {
		return fmt.Errorf("observe Abee daily recall: %w", result.Error)
	}
	return nil
}

type abeeDailyMessageIndex struct {
	db               *gorm.DB
	requirementScope *abeeDailyRequirementDebugScope
}

func (r *abeeDailyMessageIndex) bindingPredicate(environment, appID string, at time.Time) (string, error) {
	s := r.requirementScope
	if s == nil {
		return "bind_source = 'auto'", nil
	}
	if environment != s.environment || appID != s.appID {
		return "", fmt.Errorf("daily debug message scope mismatch")
	}
	if !s.active() || at.Before(s.start) || !at.Before(s.end) {
		return "FALSE", nil
	}
	return s.bindingPredicate("lark_chat_bindings"), nil
}

func NewAbeeDailyMessageIndex(db *gorm.DB) AbeeDailyMessageIndex {
	return &abeeDailyMessageIndex{db: db}
}

// Observe stores only source coordinates. The INSERT SELECT enforces current
// auto requirement binding in the same DB statement as the write.
func (r *abeeDailyMessageIndex) Observe(ctx context.Context, environment, appID, chatID, messageID, senderID string, created time.Time) error {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || strings.TrimSpace(messageID) == "" || strings.TrimSpace(senderID) == "" || created.IsZero() {
		return fmt.Errorf("Abee daily message index requires database and complete source identity")
	}
	predicate, err := r.bindingPredicate(environment, appID, created)
	if err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Exec(`
INSERT INTO lark_abee_daily_message_index
  (environment, app_id, chat_id, message_id, sender_open_id, created_at)
SELECT ?, ?, ?, ?, ?, ?
FROM lark_chat_bindings
WHERE chat_id = ? AND object_type = 'requirement'
  AND `+predicate+` AND deleted_at IS NULL
LIMIT 1
ON CONFLICT (environment, app_id, chat_id, message_id) DO NOTHING`,
		strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID),
		strings.TrimSpace(messageID), strings.TrimSpace(senderID), created.UTC(), strings.TrimSpace(chatID))
	if result.Error != nil {
		return fmt.Errorf("observe Abee daily message: %w", result.Error)
	}
	return nil
}
