package columnresolver

import (
	"context"

	"gateai_aicp/apps/backend/internal/queryengine"

	"gorm.io/gorm"
)

// TagResolver 将标签 ID 批量解析为名称。
type TagResolver struct {
	DB *gorm.DB
}

var _ queryengine.DictResolver = (*TagResolver)(nil)

func (r *TagResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypeTag
}

func (r *TagResolver) Resolve(ctx context.Context, values []string, _ queryengine.ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	if len(values) == 0 {
		return out, nil
	}
	if r == nil || r.DB == nil {
		return out, nil
	}
	var rows []struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if err := r.DB.WithContext(ctx).
		Table("tags").
		Select("id, name").
		Where("id IN ? AND deleted_at IS NULL", values).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.Name
	}
	return out, nil
}
