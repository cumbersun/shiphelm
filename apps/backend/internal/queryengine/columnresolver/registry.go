package columnresolver

import (
	"gateai_aicp/apps/backend/internal/queryengine"

	"gorm.io/gorm"
)

// NewRegistry 返回 search 构建 dicts 时使用的 DictResolver 集合。
func NewRegistry(db *gorm.DB) map[queryengine.DictResolverType]queryengine.DictResolver {
	return map[queryengine.DictResolverType]queryengine.DictResolver{
		queryengine.DictResolverTypeBusinessLine: &BusinessLineResolver{DB: db},
		queryengine.DictResolverTypePriority:     &PriorityResolver{},
		queryengine.DictResolverTypeStatus:       &StatusResolver{},
		queryengine.DictResolverTypeUser:         &UserResolver{DB: db},
		queryengine.DictResolverTypeEnum:         &EnumResolver{DB: db},
		queryengine.DictResolverTypeIteration:    &IterationResolver{DB: db},
		queryengine.DictResolverTypeProject:      &ProjectResolver{DB: db},
		queryengine.DictResolverTypeRequirement:  &RequirementResolver{DB: db},
		queryengine.DictResolverTypeIdentity:     &IdentityResolver{},
		queryengine.DictResolverTypeTag:          &TagResolver{DB: db},
		queryengine.DictResolverTypeSpace:        &SpaceResolver{DB: db},
	}
}

// NewGroupRegistry 返回视图分组组头构建 dicts 时使用的 DictResolver 集合：
// 与 NewRegistry 一致，仅迭代追加日期区间，列表单元格与筛选项展示不受影响。
func NewGroupRegistry(db *gorm.DB) map[queryengine.DictResolverType]queryengine.DictResolver {
	registry := NewRegistry(db)
	registry[queryengine.DictResolverTypeIteration] = &IterationResolver{DB: db, WithDateRange: true}
	return registry
}
