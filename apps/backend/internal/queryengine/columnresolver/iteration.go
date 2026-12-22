package columnresolver

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/iteration"
	"gateai_aicp/apps/backend/internal/queryengine"

	"gorm.io/gorm"
)

// IterationResolver 将迭代 ID 批量解析为展示名（year + name）。
// DictResolver.Type = DictResolverTypeIteration。
type IterationResolver struct {
	DB *gorm.DB
	// WithDateRange 为 true 时追加日期区间（year + name +（M.D～M.D）），仅视图分组组头使用。
	WithDateRange bool
}

var _ queryengine.DictResolver = (*IterationResolver)(nil)

func (r *IterationResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypeIteration
}

func (r *IterationResolver) Resolve(ctx context.Context, values []string, _ queryengine.ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	if len(values) == 0 {
		return out, nil
	}
	if r == nil || r.DB == nil {
		return out, nil
	}

	var rows []struct {
		ID        string    `gorm:"column:id"`
		Year      int       `gorm:"column:year"`
		Name      string    `gorm:"column:name"`
		StartDate time.Time `gorm:"column:start_date"`
		EndDate   time.Time `gorm:"column:end_date"`
	}
	if err := r.DB.WithContext(ctx).
		Table("iterations").
		Select("id, year, name, start_date, end_date").
		Where("id IN ? AND deleted_at IS NULL", values).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if r.WithDateRange {
			out[row.ID] = iteration.FormatGroupDisplayName(row.Year, row.Name, row.StartDate, row.EndDate)
			continue
		}
		out[row.ID] = iteration.FormatListDisplayName(row.Year, row.Name)
	}
	return out, nil
}
