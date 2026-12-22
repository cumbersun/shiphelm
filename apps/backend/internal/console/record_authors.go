package console

import (
	"context"
	"gorm.io/gorm"
)

type RecordAuthor struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type RecordAuthors struct {
	CreatedBy   string        `json:"createdBy,omitempty"`
	UpdatedBy   string        `json:"updatedBy,omitempty"`
	CreatedUser *RecordAuthor `json:"createdUser,omitempty" gorm:"-"`
	UpdatedUser *RecordAuthor `json:"updatedUser,omitempty" gorm:"-"`
}

// LoadRecordAuthors resolves both identities for one page in a single query.
func LoadRecordAuthors(ctx context.Context, db *gorm.DB, records []*RecordAuthors) error {
	ids := map[string]struct{}{}
	for _, row := range records {
		for _, id := range []string{row.CreatedBy, row.UpdatedBy} {
			if id != "" {
				ids[id] = struct{}{}
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	keys := make([]string, 0, len(ids))
	for id := range ids {
		keys = append(keys, id)
	}
	var people []RecordAuthor
	if err := db.WithContext(ctx).Table("users").Select("id, COALESCE(NULLIF(username,''),user_key) AS name, avatar_url").Where("id IN ?", keys).Scan(&people).Error; err != nil {
		return err
	}
	byID := make(map[string]*RecordAuthor, len(people))
	for i := range people {
		byID[people[i].ID] = &people[i]
	}
	for _, row := range records {
		row.CreatedUser = byID[row.CreatedBy]
		row.UpdatedUser = byID[row.UpdatedBy]
	}
	return nil
}
