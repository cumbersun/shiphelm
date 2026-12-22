package columnresolver

import (
	"context"

	"gateai_aicp/apps/backend/internal/queryengine"

	"gorm.io/gorm"
)

// BusinessLineResolver 将业务线 ID 批量解析为展示名。
// DictResolver.Type = DictResolverTypeBusinessLine。
type BusinessLineResolver struct {
	DB *gorm.DB
}

var _ queryengine.DictResolver = (*BusinessLineResolver)(nil)

func (r *BusinessLineResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypeBusinessLine
}

func (r *BusinessLineResolver) Resolve(ctx context.Context, values []string, _ queryengine.ResolveArgs) (map[string]string, error) {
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
	// 表名与 business_repo.resolveBusinessTable 一致，默认 business。
	if err := r.DB.WithContext(ctx).
		Table("business").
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
