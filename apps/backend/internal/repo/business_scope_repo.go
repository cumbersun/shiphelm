package repo

import (
	"context"
	"gorm.io/gorm"
)

// BusinessScopeRepo 业务线范围查询接口
// 提供用户权限范围内的 business IDs 和 space IDs 批量查询能力
type BusinessScopeRepo interface {
	// 1. 系统管理员专用
	GetAllBusinessIDs(ctx context.Context) ([]string, error)
	GetAllSpaceIDs(ctx context.Context) ([]string, error)

	// 2. 空间管理员专用
	GetManagedSpaceIDs(ctx context.Context, userID string) ([]string, error)
	GetBusinessIDsBySpaceIDs(ctx context.Context, spaceIDs []string) ([]string, error)

	// 3. 普通成员专用
	GetBusinessIDsByUserID(ctx context.Context, userID string) ([]string, error)
	GetSpaceIDsByBusinessIDs(ctx context.Context, businessIDs []string) ([]string, error)

	// 4. 默认空间专用
	GetDefaultSpaceIDs(ctx context.Context) ([]string, error)
}

type businessScopeRepoImpl struct {
	db *gorm.DB
}

// NewBusinessScopeRepo 创建业务线范围查询 Repo
func NewBusinessScopeRepo(db *gorm.DB) BusinessScopeRepo {
	return &businessScopeRepoImpl{db: db}
}

// GetAllBusinessIDs 获取所有业务线 ID（系统管理员）
func (r *businessScopeRepoImpl) GetAllBusinessIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).
		Table("space_business").
		Where("deleted_at IS NULL").
		Pluck("business_id", &ids).Error
	if err != nil {
		return nil, err
	}
	return dedupeNonEmptyUUIDStrings(ids), nil
}

// GetAllSpaceIDs 获取所有空间 ID（系统管理员）
func (r *businessScopeRepoImpl) GetAllSpaceIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).
		Table("spaces").
		Where("deleted_at IS NULL").
		Pluck("id", &ids).Error
	if err != nil {
		return nil, err
	}
	return dedupeNonEmptyUUIDStrings(ids), nil
}

// GetManagedSpaceIDs 获取空间管理员可管的空间 ID 列表
// 通过查询 role_assignments 表中用户的 SPACE_ADMIN 角色授权
func (r *businessScopeRepoImpl) GetManagedSpaceIDs(ctx context.Context, userID string) ([]string, error) {
	// 先查用户所属的用户组
	var userGroupIDs []string
	err := r.db.WithContext(ctx).
		Table("user_group_members").
		Where("user_id = ? AND deleted_at IS NULL", userID).
		Pluck("user_group_id", &userGroupIDs).Error
	if err != nil {
		return nil, err
	}

	if len(userGroupIDs) == 0 {
		return []string{}, nil
	}

	// 再查这些用户组在 role_assignments 中的 SPACE_ADMIN 授权
	var spaceIDs []string
	err = r.db.WithContext(ctx).
		Table("role_assignments").
		Where("user_group_id IN ? AND role_type = 'SPACE_ADMIN' AND deleted_at IS NULL", userGroupIDs).
		Pluck("resource_id", &spaceIDs).Error
	if err != nil {
		return nil, err
	}

	return dedupeNonEmptyUUIDStrings(spaceIDs), nil
}

// GetBusinessIDsBySpaceIDs 获取指定空间列表关联的所有业务线 ID
func (r *businessScopeRepoImpl) GetBusinessIDsBySpaceIDs(ctx context.Context, spaceIDs []string) ([]string, error) {
	if len(spaceIDs) == 0 {
		return []string{}, nil
	}

	var ids []string
	err := r.db.WithContext(ctx).
		Table("space_business").
		Where("space_id IN ? AND deleted_at IS NULL", spaceIDs).
		Pluck("business_id", &ids).Error
	if err != nil {
		return nil, err
	}

	return dedupeNonEmptyUUIDStrings(ids), nil
}

// GetBusinessIDsByUserID 返回群组直接绑定的业务线及其启用二级。
func (r *businessScopeRepoImpl) GetBusinessIDsByUserID(ctx context.Context, userID string) ([]string, error) {
	// 1. 查用户所属的用户组
	var userGroupIDs []string
	err := r.db.WithContext(ctx).
		Table("user_group_members").
		Where("user_id = ? AND deleted_at IS NULL", userID).
		Pluck("user_group_id", &userGroupIDs).Error
	if err != nil {
		return nil, err
	}

	if len(userGroupIDs) == 0 {
		return []string{}, nil
	}

	var businessIDs []string
	err = r.db.WithContext(ctx).
		Table("business_user_group_permissions").
		Where("user_group_id IN ? AND deleted_at IS NULL", userGroupIDs).
		Pluck("business_id", &businessIDs).Error
	if err != nil {
		return nil, err
	}
	businessIDs = dedupeNonEmptyUUIDStrings(businessIDs)
	if len(businessIDs) == 0 {
		return businessIDs, nil
	}

	var childIDs []string
	err = r.db.WithContext(ctx).
		Table("business").
		Where("parent_id IN ? AND status = 'ACTIVE' AND deleted_at IS NULL", businessIDs).
		Pluck("id", &childIDs).Error
	if err != nil {
		return nil, err
	}
	return dedupeNonEmptyUUIDStrings(append(businessIDs, childIDs...)), nil
}

// GetSpaceIDsByBusinessIDs 获取指定业务线列表关联的所有空间 ID
// 路径：业务线 → space_business → 空间
func (r *businessScopeRepoImpl) GetSpaceIDsByBusinessIDs(ctx context.Context, businessIDs []string) ([]string, error) {
	if len(businessIDs) == 0 {
		return []string{}, nil
	}

	var ids []string
	err := r.db.WithContext(ctx).
		Table("space_business").
		Where("business_id IN ? AND deleted_at IS NULL", businessIDs).
		Pluck("space_id", &ids).Error
	if err != nil {
		return nil, err
	}

	return dedupeNonEmptyUUIDStrings(ids), nil
}

// GetDefaultSpaceIDs 获取所有默认空间 ID（所有用户首次登录可访问）
func (r *businessScopeRepoImpl) GetDefaultSpaceIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).
		Table("spaces").
		Where("deleted_at IS NULL AND is_default = TRUE").
		Pluck("id", &ids).Error
	if err != nil {
		return nil, err
	}
	return dedupeNonEmptyUUIDStrings(ids), nil
}
