package repo

import (
	"context"
	"strings"

	"gorm.io/gorm"
)

// SpaceIDQueryRepo 空间 ID 查询接口
type SpaceIDQueryRepo interface {
	// GetSpaceIDByUserGroupID 通过用户组 ID 查询空间 ID
	GetSpaceIDByUserGroupID(ctx context.Context, userGroupID string) (string, error)
	// GetSpaceIDByBusinessID 通过业务线 ID 查询空间 ID
	GetSpaceIDByBusinessID(ctx context.Context, businessID string) (string, error)
	// GetSpaceIDByPermissionGroupID 通过权限组 ID 查询空间 ID
	GetSpaceIDByPermissionGroupID(ctx context.Context, permissionGroupID string) (string, error)
	// GetSpaceIDByTaskID 通过任务 ID 查询空间 ID（任务 → 需求 → 项目 → 空间）
	GetSpaceIDByTaskID(ctx context.Context, taskID string) (string, error)
}

type spaceIDQueryRepoImpl struct {
	db *gorm.DB
}

// NewSpaceIDQueryRepo 创建空间 ID 查询 Repo
func NewSpaceIDQueryRepo(db *gorm.DB) SpaceIDQueryRepo {
	return &spaceIDQueryRepoImpl{db: db}
}

func (r *spaceIDQueryRepoImpl) GetSpaceIDByUserGroupID(ctx context.Context, userGroupID string) (string, error) {
	var spaceID string
	err := r.db.WithContext(ctx).
		Table("user_groups").
		Where("id = ?", userGroupID).
		Select("space_id").
		Scan(&spaceID).Error
	return spaceID, err
}

func (r *spaceIDQueryRepoImpl) GetSpaceIDByBusinessID(ctx context.Context, businessID string) (string, error) {
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return "", nil
	}
	var spaceID string
	if err := r.db.WithContext(ctx).
		Table("space_business").
		Where("business_id = ? AND deleted_at IS NULL", businessID).
		Order("created_at DESC").
		Limit(1).
		Select("space_id").
		Scan(&spaceID).Error; err != nil {
		return "", err
	}
	if strings.TrimSpace(spaceID) != "" {
		return strings.TrimSpace(spaceID), nil
	}

	err := r.db.WithContext(ctx).
		Table("parent_business_info").
		Where("business_id::text = ? OR id::text = ?", businessID, businessID).
		Select("space_id").
		Limit(1).
		Scan(&spaceID).Error
	return strings.TrimSpace(spaceID), err
}

func (r *spaceIDQueryRepoImpl) GetSpaceIDByPermissionGroupID(ctx context.Context, permissionGroupID string) (string, error) {
	var spaceID string
	err := r.db.WithContext(ctx).
		Table("permission_groups").
		Where("id = ?", permissionGroupID).
		Select("space_id").
		Scan(&spaceID).Error
	return spaceID, err
}

// GetSpaceIDByTaskID 通过任务 ID 查询空间 ID
// 路径：requirement_tasks.requirement_id → requirements.project_id → projects.space_id
func (r *spaceIDQueryRepoImpl) GetSpaceIDByTaskID(ctx context.Context, taskID string) (string, error) {
	var spaceID string
	err := r.db.WithContext(ctx).
		Table("projects").
		Select("projects.space_id").
		Joins("JOIN requirements ON requirements.project_id = projects.id").
		Joins("JOIN requirement_tasks ON requirement_tasks.requirement_id = requirements.id").
		Where("requirement_tasks.id = ?", taskID).
		Scan(&spaceID).Error
	return spaceID, err
}
