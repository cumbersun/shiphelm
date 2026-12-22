package permission

import (
	"context"
)

// RoleRepo 角色相关数据库操作接口
type RoleRepo interface {
	// IsSystemAdmin 检查用户是否是系统管理员
	IsSystemAdmin(ctx context.Context, userID string) (bool, error)
	
	// IsSpaceAdmin 检查用户是否是指定空间的管理员
	IsSpaceAdmin(ctx context.Context, userID, spaceID string) (bool, error)
	
	// GetUserRoles 获取用户的所有角色
	GetUserRoles(ctx context.Context, userID string) ([]RoleInfo, error)
}

// RoleInfo 角色信息
type RoleInfo struct {
	RoleID     string
	RoleKey    string
	RoleName   string
	RoleLevel  int
	ResourceID string  // 资源 ID（空间管理员时为空间 ID）
}
