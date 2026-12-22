package productacceptance

import (
	"context"
	"github.com/google/uuid"
	"strings"
)

type ReviewerSearch struct {
	Keyword, Cursor string
	PageSize        int
}
type ReviewerOption struct {
	Value     string  `json:"value"`
	Label     string  `json:"label"`
	UserKey   string  `json:"userKey"`
	AvatarURL *string `json:"avatarUrl,omitempty"`
}
type ReviewerPage struct {
	Items      []ReviewerOption `json:"items"`
	HasMore    bool             `json:"hasMore"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

// This manager-only directory contains no requirement, role-decision or Lark ID.
func (s *Store) SearchReviewers(ctx context.Context, actor ManagementActor, input ReviewerSearch) (ReviewerPage, error) {
	out := ReviewerPage{Items: []ReviewerOption{}}
	if err := authorizeManagement(actor); err != nil {
		return out, err
	}
	input.Keyword = strings.TrimSpace(input.Keyword)
	if len(input.Keyword) > 200 {
		return out, ErrInvalidInput
	}
	if input.Cursor != "" {
		id, err := uuid.Parse(input.Cursor)
		if err != nil || id == uuid.Nil {
			return out, ErrInvalidInput
		}
		input.Cursor = id.String()
	}
	if input.PageSize == 0 {
		input.PageSize = 25
	}
	if input.PageSize < 1 || input.PageSize > 50 {
		return out, ErrInvalidInput
	}
	q := s.db.WithContext(ctx).Table("users").Select("id::text AS value,COALESCE(NULLIF(trim(username),''),NULLIF(trim(user_key),''),id::text) AS label,COALESCE(user_key,'') AS user_key,avatar_url").Where("deleted_at IS NULL AND upper(status)='ACTIVE'")
	if input.Keyword != "" {
		like := "%" + input.Keyword + "%"
		q = q.Where("(username ILIKE ? OR user_key ILIKE ?)", like, like)
	}
	if input.Cursor != "" {
		q = q.Where("id>?::uuid", input.Cursor)
	}
	rows := []ReviewerOption{}
	if err := q.Order("id").Limit(input.PageSize + 1).Scan(&rows).Error; err != nil {
		return out, err
	}
	out.HasMore = len(rows) > input.PageSize
	if out.HasMore {
		rows = rows[:input.PageSize]
		out.NextCursor = rows[len(rows)-1].Value
	}
	out.Items = rows
	return out, nil
}
