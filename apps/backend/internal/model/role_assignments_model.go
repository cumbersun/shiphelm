package model

import (
	"context"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ RoleAssignmentsModel = (*customRoleAssignmentsModel)(nil)

type (
	// RoleAssignmentsModel 角色授权 Model 接口
	RoleAssignmentsModel interface {
		// IsSystemAdmin 检查用户是否是系统管理员
		IsSystemAdmin(ctx context.Context, userID string) (bool, error)
		// IsSpaceAdmin 检查用户是否是指定空间的管理员
		IsSpaceAdmin(ctx context.Context, userID, spaceID string) (bool, error)
		// ListSpaceAdminSpaceIDs 查询用户拥有 SPACE_ADMIN 的空间 ID 列表（去重）
		ListSpaceAdminSpaceIDs(ctx context.Context, userID string) ([]string, error)
		// IsSpaceOwner 检查用户是否拥有指定空间的 OWNER 角色。
		IsSpaceOwner(ctx context.Context, userID, spaceID string) (bool, error)
	}

	customRoleAssignmentsModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

// NewRoleAssignmentsModel 创建角色授权 Model
func NewRoleAssignmentsModel(conn sqlx.SqlConn) RoleAssignmentsModel {
	return &customRoleAssignmentsModel{
		conn:  conn,
		table: "role_assignments",
	}
}

// IsSystemAdmin 检查用户是否是系统管理员
// 通过用户 ID 查询用户组，再查角色授权
func (m *customRoleAssignmentsModel) IsSystemAdmin(ctx context.Context, userID string) (bool, error) {
	query := `
		SELECT EXISTS (
			SELECT 1 
			FROM role_assignments ra
			JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id
			WHERE ugm.user_id = $1 
				AND ra.role_type = 'SYSTEM_ADMIN'
				AND ra.deleted_at IS NULL
				AND ugm.deleted_at IS NULL
		)
	`
	var is_admin bool
	err := m.conn.QueryRowCtx(ctx, &is_admin, query, userID)
	return is_admin, err
}

// IsSpaceAdmin 检查用户是否是指定空间的管理员
// 通过用户 ID 和空间 ID 查询
func (m *customRoleAssignmentsModel) IsSpaceAdmin(ctx context.Context, userID, spaceID string) (bool, error) {
	query := `
		SELECT EXISTS (
			SELECT 1 
			FROM role_assignments ra
			JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id
			WHERE ugm.user_id = $1
				AND ra.role_type = 'SPACE_ADMIN'
				AND ra.resource_id = $2
				AND ra.deleted_at IS NULL
				AND ugm.deleted_at IS NULL
		)
	`
	var is_admin bool
	err := m.conn.QueryRowCtx(ctx, &is_admin, query, userID, spaceID)
	return is_admin, err
}

// ListSpaceAdminSpaceIDs 查询用户拥有 SPACE_ADMIN 的空间 ID 列表（去重）
func (m *customRoleAssignmentsModel) ListSpaceAdminSpaceIDs(ctx context.Context, userID string) ([]string, error) {
	query := `
		SELECT DISTINCT ra.resource_id
		FROM role_assignments ra
		JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id
		WHERE ugm.user_id = $1
			AND ra.role_type = 'SPACE_ADMIN'
			AND ra.deleted_at IS NULL
			AND ugm.deleted_at IS NULL
			AND ra.resource_id IS NOT NULL
	`
	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, userID); err != nil {
		return nil, err
	}
	return ids, nil
}

// IsSpaceOwner 仅匹配带有明确 resource_id 的空间级 OWNER 授权。
// 历史 resource_id=NULL 的全局 OWNER 不再参与空间鉴权，避免权限扩散到其他空间。
func (m *customRoleAssignmentsModel) IsSpaceOwner(ctx context.Context, userID, spaceID string) (bool, error) {
	query := `
		SELECT EXISTS (
			SELECT 1
			FROM role_assignments ra
			JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id
			WHERE ugm.user_id = $1
				AND ra.role_type = 'OWNER'
				AND ra.resource_id = $2
				AND ra.deleted_at IS NULL
				AND ugm.deleted_at IS NULL
		)
	`
	var isOwner bool
	err := m.conn.QueryRowCtx(ctx, &isOwner, query, userID, spaceID)
	return isOwner, err
}
