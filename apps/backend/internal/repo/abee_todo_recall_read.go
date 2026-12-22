package repo

import (
	"context"
	"fmt"
	"strings"
)

// IsSourceRecalled reads only a durable cancellation tombstone in the exact
// app and chat scope. Missing or unavailable evidence never confirms a recall.
func (r *AbeeTodoRepository) IsSourceRecalled(ctx context.Context, environment, appID, chatID, sourceMessageID string) (bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" || strings.TrimSpace(sourceMessageID) == "" {
		return false, fmt.Errorf("Abee TODO recall read requires exact source scope")
	}
	var recalled bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM lark_abee_group_todo_sources WHERE environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND recalled_at IS NOT NULL)`, environment, appID, chatID, sourceMessageID).Scan(&recalled).Error
	if err != nil {
		return false, fmt.Errorf("read Abee TODO source recall: %w", err)
	}
	return recalled, nil
}
