package model

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ PermissionGroupItemsModel = (*customPermissionGroupItemsModel)(nil)

type (
	// PermissionGroupItemsModel 权限组项目 Model 接口
	PermissionGroupItemsModel interface {
		// FindPermissionItemIDs 查询权限组包含的权限项 ID 列表
		FindPermissionItemIDs(ctx context.Context, groupIDs []string) ([]string, error)
	}

	customPermissionGroupItemsModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

// NewPermissionGroupItemsModel 创建权限组项目 Model
func NewPermissionGroupItemsModel(conn sqlx.SqlConn) PermissionGroupItemsModel {
	return &customPermissionGroupItemsModel{
		conn:  conn,
		table: "permission_group_items",
	}
}

// FindPermissionItemIDs 查询权限组包含的权限项 ID 列表
func (m *customPermissionGroupItemsModel) FindPermissionItemIDs(ctx context.Context, groupIDs []string) ([]string, error) {
	if len(groupIDs) == 0 {
		return []string{}, nil
	}

	query := fmt.Sprintf(`
		SELECT DISTINCT permission_item_id 
		FROM %s 
		WHERE group_id = ANY($1::uuid[])
			AND deleted_at IS NULL
	`, m.table)

	args := []any{groupIDs}
	var permissionItemIDs []string
	err := m.conn.QueryRowsCtx(ctx, &permissionItemIDs, query, args...)
	if err != nil {
		return nil, err
	}
	return permissionItemIDs, nil
}
