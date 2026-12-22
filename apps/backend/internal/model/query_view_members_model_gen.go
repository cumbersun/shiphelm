package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	QueryViewMembersModel interface {
		Insert(ctx context.Context, data *QueryViewMembers) (sql.Result, error)
		FindByViewID(ctx context.Context, viewID string) ([]*QueryViewMembers, error)
		FindByViewIDs(ctx context.Context, viewIDs []string) ([]*QueryViewMembers, error)
		FindByUserID(ctx context.Context, userID string) ([]*QueryViewMembers, error)
		FindByUserOrGroup(ctx context.Context, userID string, groupIDs []string) ([]*QueryViewMembers, error)
		FindOneByViewIDAndUserID(ctx context.Context, viewID, userID string) (*QueryViewMembers, error)
	}

	defaultQueryViewMembersModel struct {
		conn  sqlx.SqlConn
		table string
	}

	QueryViewMembers struct {
		Id         string         `db:"id"`
		ViewId     string         `db:"view_id"`
		UserId     sql.NullString `db:"user_id"`
		GroupId    sql.NullString `db:"group_id"`
		Permission string         `db:"permission"`
		CreatedAt  time.Time      `db:"created_at"`
		CreatedBy  string         `db:"created_by"`
		UpdatedBy  sql.NullString `db:"updated_by"`
		DeletedAt  sql.NullTime   `db:"deleted_at"`
	}
)

func NewQueryViewMembersModel(conn sqlx.SqlConn) QueryViewMembersModel {
	return &defaultQueryViewMembersModel{
		conn:  conn,
		table: `"public"."query_view_members"`,
	}
}

func (m *defaultQueryViewMembersModel) Insert(ctx context.Context, data *QueryViewMembers) (sql.Result, error) {
	query := fmt.Sprintf(`insert into %s (
		id, view_id, user_id, group_id, permission,
		created_at, created_by, updated_by, deleted_at
	) values (
		$1, $2, $3, $4, $5,
		$6, $7, $8, $9
	)`, m.table)
	return m.conn.ExecCtx(
		ctx,
		query,
		data.Id,
		data.ViewId,
		data.UserId,
		data.GroupId,
		data.Permission,
		data.CreatedAt,
		data.CreatedBy,
		data.UpdatedBy,
		data.DeletedAt,
	)
}

// nullIfEmpty returns nil for empty strings (→ SQL NULL), or the string pointer otherwise.
func qvmNullIfEmpty(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func (m *defaultQueryViewMembersModel) FindByViewID(ctx context.Context, viewID string) ([]*QueryViewMembers, error) {
	query := fmt.Sprintf(`select
		id, view_id, user_id, group_id, permission,
		created_at, created_by, updated_by, deleted_at
	from %s
	where view_id = $1 and deleted_at is null
	order by created_at asc`, m.table)
	var rows []*QueryViewMembers
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, viewID); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *defaultQueryViewMembersModel) FindByViewIDs(ctx context.Context, viewIDs []string) ([]*QueryViewMembers, error) {
	if len(viewIDs) == 0 {
		return []*QueryViewMembers{}, nil
	}
	placeholders := make([]string, 0, len(viewIDs))
	args := make([]any, 0, len(viewIDs))
	for i, viewID := range viewIDs {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, strings.TrimSpace(viewID))
	}

	query := fmt.Sprintf(`select
		id, view_id, user_id, group_id, permission,
		created_at, created_by, updated_by, deleted_at
	from %s
	where view_id in (%s) and deleted_at is null
	order by created_at asc`, m.table, strings.Join(placeholders, ","))
	var rows []*QueryViewMembers
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *defaultQueryViewMembersModel) FindByUserID(ctx context.Context, userID string) ([]*QueryViewMembers, error) {
	query := fmt.Sprintf(`select
		id, view_id, user_id, group_id, permission,
		created_at, created_by, updated_by, deleted_at
	from %s
	where user_id = $1 and deleted_at is null
	order by created_at asc`, m.table)
	var rows []*QueryViewMembers
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, strings.TrimSpace(userID)); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *defaultQueryViewMembersModel) FindByUserOrGroup(ctx context.Context, userID string, groupIDs []string) ([]*QueryViewMembers, error) {
	var conditions []string
	var args []any
	idx := 1

	conditions = append(conditions, fmt.Sprintf("user_id = $%d", idx))
	args = append(args, strings.TrimSpace(userID))
	idx++

	if len(groupIDs) > 0 {
		placeholders := make([]string, 0, len(groupIDs))
		for _, gid := range groupIDs {
			gid = strings.TrimSpace(gid)
			if gid == "" {
				continue
			}
			placeholders = append(placeholders, fmt.Sprintf("$%d", idx))
			args = append(args, gid)
			idx++
		}
		if len(placeholders) > 0 {
			conditions = append(conditions, fmt.Sprintf("group_id in (%s)", strings.Join(placeholders, ",")))
		}
	}

	query := fmt.Sprintf(`select
		id, view_id, user_id, group_id, permission,
		created_at, created_by, updated_by, deleted_at
	from %s
	where (%s) and deleted_at is null
	order by created_at asc`, m.table, strings.Join(conditions, " or "))

	var rows []*QueryViewMembers
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *defaultQueryViewMembersModel) FindOneByViewIDAndUserID(ctx context.Context, viewID, userID string) (*QueryViewMembers, error) {
	query := fmt.Sprintf(`select
		id, view_id, user_id, group_id, permission,
		created_at, created_by, updated_by, deleted_at
	from %s
	where view_id = $1 and user_id = $2 and deleted_at is null
	limit 1`, m.table)
	var out QueryViewMembers
	if err := m.conn.QueryRowCtx(ctx, &out, query, viewID, strings.TrimSpace(userID)); err != nil {
		if err == sqlx.ErrNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &out, nil
}
