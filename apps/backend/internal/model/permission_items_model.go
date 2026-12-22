package model

import (
	"context"
	"fmt"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ PermissionItemsModel = (*customPermissionItemsModel)(nil)

type (
	// PermissionItemsModel 权限项 Model 接口
	PermissionItemsModel interface {
		// HasPermission 检查权限项列表中是否包含指定接口
		HasPermission(ctx context.Context, itemIDs []string, apiPath, httpMethod string) (bool, error)
		// HasAnyPermissionKey checks the caller's already-resolved permission item
		// IDs against stable platform permission keys.
		HasAnyPermissionKey(ctx context.Context, itemIDs, itemKeys []string) (bool, error)
		// FindByAPI 通过 API 路径和方法查询权限项
		FindByAPI(ctx context.Context, apiPath, httpMethod string) (*PermissionItems, error)
	}

	customPermissionItemsModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

// NewPermissionItemsModel 创建权限项 Model
func NewPermissionItemsModel(conn sqlx.SqlConn) PermissionItemsModel {
	return &customPermissionItemsModel{
		conn:  conn,
		table: "permission_items",
	}
}

func (m *customPermissionItemsModel) HasAnyPermissionKey(ctx context.Context, itemIDs, itemKeys []string) (bool, error) {
	if len(itemIDs) == 0 || len(itemKeys) == 0 {
		return false, nil
	}
	query := fmt.Sprintf(`
		SELECT EXISTS (
			SELECT 1 FROM %s
			WHERE id = ANY($1::uuid[])
			  AND item_key = ANY($2::text[])
			  AND deleted_at IS NULL
		)
	`, m.table)
	var allowed bool
	if err := m.conn.QueryRowCtx(ctx, &allowed, query, pq.Array(itemIDs), pq.Array(itemKeys)); err != nil {
		return false, err
	}
	return allowed, nil
}

// HasPermission 检查权限项列表中是否包含指定接口
func (m *customPermissionItemsModel) HasPermission(ctx context.Context, itemIDs []string, apiPath, httpMethod string) (bool, error) {
	if len(itemIDs) == 0 {
		return false, nil
	}

	query := fmt.Sprintf(`
		SELECT EXISTS (
			SELECT 1
			FROM %s
			WHERE id = ANY($1::uuid[])
				AND api_path = $2
				AND http_method = $3
				AND deleted_at IS NULL
		)
	`, m.table)

	var allowed bool
	if err := m.conn.QueryRowCtx(ctx, &allowed, query, pq.Array(itemIDs), apiPath, httpMethod); err != nil {
		return false, err
	}
	return allowed, nil
}

// FindByAPI 通过 API 路径和方法查询权限项
func (m *customPermissionItemsModel) FindByAPI(ctx context.Context, apiPath, httpMethod string) (*PermissionItems, error) {
	query := fmt.Sprintf(`
		SELECT %s 
		FROM %s 
		WHERE api_path = $1 
			AND http_method = $2
			AND deleted_at IS NULL
	`, permissionItemsRows, m.table)

	var item PermissionItems
	err := m.conn.QueryRowCtx(ctx, &item, query, apiPath, httpMethod)
	if err != nil {
		return nil, err
	}
	return &item, nil
}
