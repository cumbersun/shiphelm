/*
 * @file internal/model/query_view_management.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package model

import (
	"context"
	"fmt"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func (m *defaultQueryViewModel) CreateManagedWithMembers(ctx context.Context, v *QueryView, members []*QueryViewMembers, folderID, settings string) error {
	return m.CreateManagedWithMembersAndQuickFilters(ctx, v, members, nil, folderID, settings, nil)
}

// Commit the new view, ACL, quick filters, settings, spaces and folder subscribers' favorites in one transaction.
func (m *defaultQueryViewModel) CreateManagedWithMembersAndQuickFilters(ctx context.Context, v *QueryView, members []*QueryViewMembers, filters []*QueryViewQuickFilter, folderID, settings string, spaces []string) error {
	return m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		conn := sqlx.NewSqlConnFromSession(session)
		if folderID != "" {
			var id string
			if err := conn.QueryRowCtx(ctx, &id, `SELECT id FROM query_view_folders WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, folderID); err != nil {
				return fmt.Errorf("所属文件夹不可用: %w", err)
			}
		}
		if err := insertQueryViewWithConn(ctx, conn, m.table, v); err != nil {
			return err
		}
		if err := batchInsertQueryViewMembersWithConn(ctx, conn, members); err != nil {
			return err
		}
		if err := batchInsertQueryViewQuickFiltersWithConn(ctx, conn, filters); err != nil {
			return err
		}
		if _, err := conn.ExecCtx(ctx, `INSERT INTO query_view_settings(view_id,folder_id,settings) VALUES($1,NULLIF($2,'')::uuid,$3::jsonb)`, v.Id, folderID, settings); err != nil {
			return err
		}
		for _, space := range spaces {
			if _, err := conn.ExecCtx(ctx, `INSERT INTO view_spaces(view_id,space_id,created_at) VALUES($1,$2,now())`, v.Id, space); err != nil {
				return err
			}
		}
		if folderID != "" {
			// Snapshot folder subscribers into independent view records. Later reads
			// never infer favorites from the folder, so individual removal persists.
			if _, err := conn.ExecCtx(ctx, `INSERT INTO query_view_favorites(user_id,kind,target_id)
                SELECT user_id,'view',$1 FROM query_view_favorites
                WHERE kind='folder' AND target_id=$2
                ON CONFLICT DO NOTHING`, v.Id, folderID); err != nil {
				return err
			}
		}
		return nil
	})
}
