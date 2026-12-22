package columnresolver

import (
	"context"

	"gateai_aicp/apps/backend/internal/queryengine"

	"gorm.io/gorm"
)

// UserResolver 将用户 ID 批量解析为展示名（username）。
// DictResolver.Type = DictResolverTypeUser。
type UserResolver struct {
	DB *gorm.DB
}

var _ queryengine.DictResolver = (*UserResolver)(nil)

func (r *UserResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypeUser
}

func (r *UserResolver) Resolve(ctx context.Context, values []string, _ queryengine.ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	if len(values) == 0 {
		return out, nil
	}
	if r == nil || r.DB == nil {
		return out, nil
	}

	var rows []struct {
		ID       string `gorm:"column:id"`
		Username string `gorm:"column:username"`
	}
	if err := r.DB.WithContext(ctx).
		Table("users").
		Select("id, username").
		Where("id IN ? AND deleted_at IS NULL", values).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.Username
	}
	return out, nil
}
