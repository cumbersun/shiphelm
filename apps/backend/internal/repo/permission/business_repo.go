package permission

import (
	"context"
)

// BusinessRepo 业务线相关数据库操作接口
type BusinessRepo interface {
	// GetUserAuthorizedBusinessIDs 获取用户有权限的业务线 ID 列表
	GetUserAuthorizedBusinessIDs(ctx context.Context, userID, spaceID string) ([]string, error)
	
	// HasBusinessPermission 检查用户是否有某业务线的某权限组
	HasBusinessPermission(ctx context.Context, userID, businessID, permissionGroupKey string) (bool, error)
}
