package permission

import (
	"context"
)

// PermissionRepo 权限相关数据库操作接口
type PermissionRepo interface {
	// CheckAPIPermission 检查用户是否有某接口调用权限
	CheckAPIPermission(ctx context.Context, userID, apiPath, httpMethod string) (bool, error)
	
	// CheckResourcePermission 检查用户是否有某资源的某操作权限
	CheckResourcePermission(ctx context.Context, userID, resourceType, operationType string) (bool, error)
	
	// CheckResourceAccess 检查用户对某具体资源是否有访问权限
	CheckResourceAccess(ctx context.Context, userID, resourceType, resourceID string) (bool, error)
}

// ResourceCheck 资源检查项
type ResourceCheck struct {
	Type string  // 资源类型：space/project/requirement/card
	ID   string  // 资源 ID
}
