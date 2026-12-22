package model

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ BusinessUserGroupPermissionsModel = (*customBusinessUserGroupPermissionsModel)(nil)

type (
	// BusinessUserGroupPermissionsModel 业务线用户组权限 Model 接口
	BusinessUserGroupPermissionsModel interface {
		// FindPermissionGroupIDs 查询用户组被授权的权限组 ID 列表
		FindPermissionGroupIDs(ctx context.Context, userGroupIDs []string) ([]string, error)
		// FindPermissionGroupIDsByBusiness 查询用户在指定业务线下被授权的权限组 ID 列表
		FindPermissionGroupIDsByBusiness(ctx context.Context, userGroupIDs []string, businessID string) ([]string, error)
	}

	customBusinessUserGroupPermissionsModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

// NewBusinessUserGroupPermissionsModel 创建业务线用户组权限 Model
func NewBusinessUserGroupPermissionsModel(conn sqlx.SqlConn) BusinessUserGroupPermissionsModel {
	return &customBusinessUserGroupPermissionsModel{
		conn:  conn,
		table: "business_user_group_permissions",
	}
}

// FindPermissionGroupIDs 查询用户组被授权的权限组 ID 列表
// 不限制业务线（business_id 为 NULL 或任意值）
func (m *customBusinessUserGroupPermissionsModel) FindPermissionGroupIDs(ctx context.Context, userGroupIDs []string) ([]string, error) {
	if len(userGroupIDs) == 0 {
		return []string{}, nil
	}

	// ANY($1) 需要单个 uuid[] 参数：传整段 []string 并展开，与 FindPermissionGroupIDsByBusiness 一致。
	query := fmt.Sprintf(`
		SELECT DISTINCT permission_group_id 
		FROM %s 
		WHERE user_group_id = ANY($1::uuid[])
			AND permission_group_id IS NOT NULL
			AND deleted_at IS NULL
	`, m.table)

	args := []any{userGroupIDs}
	var permissionGroupIDs []string
	err := m.conn.QueryRowsCtx(ctx, &permissionGroupIDs, query, args...)
	if err != nil {
		return nil, err
	}
	return permissionGroupIDs, nil
}

// FindPermissionGroupIDsByBusiness 查询用户在指定业务线下被授权的权限组 ID 列表
// businessID 为 "" 或 "00000000-0000-0000-0000-000000000000" 时查询所有业务线（包括 NULL）
func (m *customBusinessUserGroupPermissionsModel) FindPermissionGroupIDsByBusiness(ctx context.Context, userGroupIDs []string, businessID string) ([]string, error) {
	if len(userGroupIDs) == 0 {
		return []string{}, nil
	}

	var query string
	var args []any

	if businessID == "" || businessID == "00000000-0000-0000-0000-000000000000" {
		// 查询所有业务线（包括 NULL）
		query = fmt.Sprintf(`
			SELECT DISTINCT permission_group_id 
			FROM %s 
			WHERE user_group_id = ANY($1::uuid[])
				AND permission_group_id IS NOT NULL
				AND deleted_at IS NULL
		`, m.table)
		args = []any{userGroupIDs}
	} else {
		// 查询特定业务线或所有业务线（business_id 为 NULL 或指定值）
		query = fmt.Sprintf(`
			SELECT DISTINCT permission_group_id 
			FROM %s 
			WHERE user_group_id = ANY($1::uuid[])
				AND permission_group_id IS NOT NULL
				AND (business_id IS NULL OR business_id = $2)
				AND deleted_at IS NULL
		`, m.table)
		args = []any{userGroupIDs, businessID}
	}

	var permissionGroupIDs []string
	err := m.conn.QueryRowsCtx(ctx, &permissionGroupIDs, query, args...)
	if err != nil {
		return nil, err
	}
	return permissionGroupIDs, nil
}
