package repo

import (
	"context"

	"gorm.io/gorm"
)

// AbeeTodoGroupBindingReader reuses the canonical binding queries; TODOs do
// not infer requirement identity from a chat name or from old message text.
type AbeeTodoGroupBindingReader struct{ db *gorm.DB }

func NewAbeeTodoGroupBindingReader(db *gorm.DB) *AbeeTodoGroupBindingReader {
	return &AbeeTodoGroupBindingReader{db: db}
}

func (r *AbeeTodoGroupBindingReader) Scope(ctx context.Context, chatID string) (string, error) {
	return AbeeGroupScopeForChat(ctx, r.db, chatID)
}

func (r *AbeeTodoGroupBindingReader) AutoRequirements(ctx context.Context, chatID string) ([]AbeeAutoRequirement, error) {
	return AbeeAutoRequirementsForChat(ctx, r.db, chatID)
}
