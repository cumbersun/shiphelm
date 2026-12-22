package repo

import (
	"context"
	"time"

	"gorm.io/gorm"
)

type FeedbackChatBinding struct {
	FeedbackID string    `gorm:"column:feedback_id"`
	ChatID     string    `gorm:"column:chat_id"`
	ChatName   string    `gorm:"column:chat_name"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

func (FeedbackChatBinding) TableName() string { return "feedback_chat_bindings" }

type FeedbackChatBindingRepository struct{ DB *gorm.DB }

func (r FeedbackChatBindingRepository) Create(ctx context.Context, rows []FeedbackChatBinding) error {
	if err := (&sqlFeedbackRepository{db: r.DB}).requireTransaction(); err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	return r.DB.WithContext(ctx).Create(&rows).Error
}
func (r FeedbackChatBindingRepository) List(ctx context.Context, id string) ([]FeedbackChatBinding, error) {
	rows := []FeedbackChatBinding{}
	err := r.DB.WithContext(ctx).Where("feedback_id=?", id).Order("created_at, chat_id").Find(&rows).Error
	return rows, err
}
