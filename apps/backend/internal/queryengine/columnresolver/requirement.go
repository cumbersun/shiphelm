package columnresolver

import (
	"context"

	"gateai_aicp/apps/backend/internal/queryengine"

	"gorm.io/gorm"
)

// RequirementResolver 将需求 ID 批量解析为需求标题。
// DictResolver.Type = DictResolverTypeRequirement。
type RequirementResolver struct {
	DB *gorm.DB
}

var _ queryengine.DictResolver = (*RequirementResolver)(nil)

func (r *RequirementResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypeRequirement
}

func (r *RequirementResolver) Resolve(ctx context.Context, values []string, _ queryengine.ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	if len(values) == 0 {
		return out, nil
	}
	if r == nil || r.DB == nil {
		return out, nil
	}

	var rows []struct {
		ID    string `gorm:"column:id"`
		Title string `gorm:"column:title"`
	}
	if err := r.DB.WithContext(ctx).
		Table("requirements").
		Select("id, title").
		Where("id IN ? AND deleted_at IS NULL", values).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.Title
	}
	return out, nil
}
