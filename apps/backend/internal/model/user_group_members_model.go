package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ UserGroupMembersModel = (*customUserGroupMembersModel)(nil)

type (
	// UserGroupMembersModel 用户组成员 Model 接口
	UserGroupMembersModel interface {
		// FindUserGroupIDs 查询用户在所有空间下的用户组 ID 列表
		FindUserGroupIDs(ctx context.Context, userID string) ([]string, error)
		// FindUserGroupIDsBySpace 查询用户在指定空间下的用户组 ID 列表
		FindUserGroupIDsBySpace(ctx context.Context, userID, spaceID string) ([]string, error)
		// UserSharesAnySpace 判断用户是否属于给定空间中的至少一个。
		UserSharesAnySpace(ctx context.Context, userID string, spaceIDs []string) (bool, error)
	}

	customUserGroupMembersModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

// NewUserGroupMembersModel 创建用户组成员 Model
func NewUserGroupMembersModel(conn sqlx.SqlConn) UserGroupMembersModel {
	return &customUserGroupMembersModel{
		conn:  conn,
		table: "user_group_members",
	}
}

// FindUserGroupIDs 查询用户在所有空间下的用户组 ID 列表
func (m *customUserGroupMembersModel) FindUserGroupIDs(ctx context.Context, userID string) ([]string, error) {
	query := fmt.Sprintf(`
		SELECT DISTINCT ugm.user_group_id 
		FROM %s ugm
		WHERE ugm.user_id = $1 
			AND ugm.deleted_at IS NULL
	`, m.table)

	var groupIDs []string
	err := m.conn.QueryRowsCtx(ctx, &groupIDs, query, userID)
	if err != nil {
		return nil, err
	}
	return groupIDs, nil
}

// FindUserGroupIDsBySpace 查询用户在指定空间下的用户组 ID 列表
// 通过 user_groups 表的 space_id 字段进行过滤
func (m *customUserGroupMembersModel) FindUserGroupIDsBySpace(ctx context.Context, userID, spaceID string) ([]string, error) {
	query := fmt.Sprintf(`
		SELECT DISTINCT ugm.user_group_id 
		FROM %s ugm
		JOIN user_groups ug ON ug.id = ugm.user_group_id
		WHERE ugm.user_id = $1 
			AND ug.space_id = $2
			AND ugm.deleted_at IS NULL
			AND ug.deleted_at IS NULL
	`, m.table)

	var groupIDs []string
	err := m.conn.QueryRowsCtx(ctx, &groupIDs, query, userID, spaceID)
	if err != nil {
		return nil, err
	}
	return groupIDs, nil
}

// UserSharesAnySpace 判断用户是否在给定空间中至少有一个未删除的用户组成员身份。
// 口径与人员目录的空间过滤一致：user_group_members 关联 user_groups.space_id。
func (m *customUserGroupMembersModel) UserSharesAnySpace(ctx context.Context, userID string, spaceIDs []string) (bool, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, nil
	}
	args := make([]any, 0, 1+len(spaceIDs))
	args = append(args, userID)
	placeholders := make([]string, 0, len(spaceIDs))
	for _, raw := range spaceIDs {
		spaceID := strings.TrimSpace(raw)
		if spaceID == "" {
			continue
		}
		args = append(args, spaceID)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	if len(placeholders) == 0 {
		return false, nil
	}
	query := fmt.Sprintf(`
		SELECT 1
		FROM %s ugm
		INNER JOIN user_groups ug ON ug.id = ugm.user_group_id AND ug.deleted_at IS NULL
		WHERE ugm.user_id = $1
			AND ugm.deleted_at IS NULL
			AND ug.space_id IN (%s)
		LIMIT 1
	`, m.table, strings.Join(placeholders, ","))
	var one int
	if err := m.conn.QueryRowCtx(ctx, &one, query, args...); err != nil {
		if IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
