package localconversation

import (
	"context"
	"errors"
	"gorm.io/gorm"
)

// FindSendReceipt only observes committed sends owned by the caller. An absent
// receipt means unknown (a transaction may still be running), never rejected.
func (r *sqlRepository) FindSendReceipt(ctx context.Context, user, key string) (*Conversation, error) {
	var row Conversation
	err := r.db.WithContext(ctx).Table("local_conversations c").Select("c.*").Joins("JOIN local_conversation_messages m ON m.conversation_id=c.id").Where("c.user_id=? AND m.client_request_id=? AND m.role='user'", user, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = r.attachSendReceipt(ctx, &row, key); err != nil {
		return nil, err
	}
	return &row, nil
}
func (r *sqlRepository) attachSendReceipt(ctx context.Context, row *Conversation, key string) error {
	var message Message
	if err := r.db.WithContext(ctx).Where("conversation_id=? AND client_request_id=? AND role='user'", row.ID, key).Take(&message).Error; err != nil {
		return err
	}
	if message.RunID == nil {
		return gorm.ErrRecordNotFound
	}
	var run Run
	if err := r.db.WithContext(ctx).Where("id=? AND conversation_id=? AND user_id=?", *message.RunID, row.ID, row.UserID).Take(&run).Error; err != nil {
		return err
	}
	row.SendReceipt = &SendReceipt{Message: message, Run: run}
	return nil
}
