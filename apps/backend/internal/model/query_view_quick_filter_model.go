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
	QueryViewQuickFilterModel interface {
		Insert(ctx context.Context, data *QueryViewQuickFilter) (sql.Result, error)
		FindOne(ctx context.Context, id string) (*QueryViewQuickFilter, error)
		FindOneByViewAndID(ctx context.Context, viewID, id string) (*QueryViewQuickFilter, error)
		ListByViewID(ctx context.Context, viewID string) ([]*QueryViewQuickFilter, error)
		ListNamesByViewID(ctx context.Context, viewID string) ([]string, error)
		Update(ctx context.Context, data *QueryViewQuickFilter) (sql.Result, error)
		SoftDelete(ctx context.Context, id string, now time.Time) (sql.Result, error)
		SoftDeleteByViewID(ctx context.Context, viewID string, now time.Time) (sql.Result, error)
	}

	defaultQueryViewQuickFilterModel struct {
		conn  sqlx.SqlConn
		table string
	}

	QueryViewQuickFilter struct {
		Id           string       `db:"id"`
		ViewId       string       `db:"view_id"`
		Name         string       `db:"name"`
		CombineLogic string       `db:"combine_logic"`
		Filter       string       `db:"filter"`
		CreatedBy    string       `db:"created_by"`
		CreatedAt    time.Time    `db:"created_at"`
		UpdatedAt    time.Time    `db:"updated_at"`
		DeletedAt    sql.NullTime `db:"deleted_at"`
	}
)

func NewQueryViewQuickFilterModel(conn sqlx.SqlConn) QueryViewQuickFilterModel {
	return &defaultQueryViewQuickFilterModel{
		conn:  conn,
		table: `"public"."query_view_quick_filters"`,
	}
}

func (m *defaultQueryViewQuickFilterModel) Insert(ctx context.Context, data *QueryViewQuickFilter) (sql.Result, error) {
	if data == nil {
		return nil, fmt.Errorf("quick filter is required")
	}
	query := fmt.Sprintf(`insert into %s (
		id, view_id, name, combine_logic, filter,
		created_by, created_at, updated_at, deleted_at
	) values (
		$1, $2, $3, $4, $5::jsonb,
		$6, $7, $8, $9
	)`, m.table)
	return m.conn.ExecCtx(
		ctx,
		query,
		data.Id,
		data.ViewId,
		data.Name,
		data.CombineLogic,
		data.Filter,
		data.CreatedBy,
		data.CreatedAt,
		data.UpdatedAt,
		data.DeletedAt,
	)
}

func (m *defaultQueryViewQuickFilterModel) FindOne(ctx context.Context, id string) (*QueryViewQuickFilter, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrNotFound
	}
	query := fmt.Sprintf(`select
		id, view_id, name, combine_logic, filter::text as filter,
		created_by, created_at, updated_at, deleted_at
	from %s where id = $1 and deleted_at is null limit 1`, m.table)
	var row QueryViewQuickFilter
	if err := m.conn.QueryRowCtx(ctx, &row, query, id); err != nil {
		if err == sqlx.ErrNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

func (m *defaultQueryViewQuickFilterModel) FindOneByViewAndID(ctx context.Context, viewID, id string) (*QueryViewQuickFilter, error) {
	viewID = strings.TrimSpace(viewID)
	id = strings.TrimSpace(id)
	if viewID == "" || id == "" {
		return nil, ErrNotFound
	}
	query := fmt.Sprintf(`select
		id, view_id, name, combine_logic, filter::text as filter,
		created_by, created_at, updated_at, deleted_at
	from %s where view_id = $1 and id = $2 and deleted_at is null limit 1`, m.table)
	var row QueryViewQuickFilter
	if err := m.conn.QueryRowCtx(ctx, &row, query, viewID, id); err != nil {
		if err == sqlx.ErrNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

func (m *defaultQueryViewQuickFilterModel) ListByViewID(ctx context.Context, viewID string) ([]*QueryViewQuickFilter, error) {
	viewID = strings.TrimSpace(viewID)
	if viewID == "" {
		return []*QueryViewQuickFilter{}, nil
	}
	query := fmt.Sprintf(`select
		id, view_id, name, combine_logic, filter::text as filter,
		created_by, created_at, updated_at, deleted_at
	from %s
	where view_id = $1 and deleted_at is null
	order by created_at asc, id asc`, m.table)
	var rows []*QueryViewQuickFilter
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, viewID); err != nil {
		return nil, err
	}
	if rows == nil {
		return []*QueryViewQuickFilter{}, nil
	}
	return rows, nil
}

func (m *defaultQueryViewQuickFilterModel) ListNamesByViewID(ctx context.Context, viewID string) ([]string, error) {
	viewID = strings.TrimSpace(viewID)
	if viewID == "" {
		return []string{}, nil
	}
	type nameRow struct {
		Name string `db:"name"`
	}
	query := fmt.Sprintf(`select name from %s where view_id = $1 and deleted_at is null`, m.table)
	var rows []nameRow
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, viewID); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	return names, nil
}

func (m *defaultQueryViewQuickFilterModel) Update(ctx context.Context, data *QueryViewQuickFilter) (sql.Result, error) {
	if data == nil {
		return nil, fmt.Errorf("quick filter is required")
	}
	query := fmt.Sprintf(`update %s set
		name = $2,
		combine_logic = $3,
		filter = $4::jsonb,
		updated_at = $5
	where id = $1 and deleted_at is null`, m.table)
	return m.conn.ExecCtx(ctx, query, data.Id, data.Name, data.CombineLogic, data.Filter, data.UpdatedAt)
}

func (m *defaultQueryViewQuickFilterModel) SoftDelete(ctx context.Context, id string, now time.Time) (sql.Result, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrNotFound
	}
	query := fmt.Sprintf(`update %s set deleted_at = $2, updated_at = $2 where id = $1 and deleted_at is null`, m.table)
	return m.conn.ExecCtx(ctx, query, id, now)
}

func (m *defaultQueryViewQuickFilterModel) SoftDeleteByViewID(ctx context.Context, viewID string, now time.Time) (sql.Result, error) {
	viewID = strings.TrimSpace(viewID)
	if viewID == "" {
		return nil, fmt.Errorf("view id is required")
	}
	query := fmt.Sprintf(`update %s set deleted_at = $2, updated_at = $2 where view_id = $1 and deleted_at is null`, m.table)
	return m.conn.ExecCtx(ctx, query, viewID, now)
}

func batchInsertQueryViewQuickFiltersWithConn(ctx context.Context, conn sqlx.SqlConn, rows []*QueryViewQuickFilter) error {
	if len(rows) == 0 {
		return nil
	}
	const quickFilterTable = `"public"."query_view_quick_filters"`
	var queryBuilder strings.Builder
	queryBuilder.WriteString(`insert into ` + quickFilterTable + ` (
		id, view_id, name, combine_logic, filter,
		created_by, created_at, updated_at, deleted_at
	) values `)

	args := make([]any, 0, len(rows)*9)
	placeholder := 1
	for i, row := range rows {
		if row == nil {
			return fmt.Errorf("quick filter at index %d is nil", i)
		}
		if i > 0 {
			queryBuilder.WriteString(",")
		}
		queryBuilder.WriteString(fmt.Sprintf(
			"($%d,$%d,$%d,$%d,$%d::jsonb,$%d,$%d,$%d,$%d)",
			placeholder, placeholder+1, placeholder+2, placeholder+3, placeholder+4,
			placeholder+5, placeholder+6, placeholder+7, placeholder+8,
		))
		placeholder += 9
		args = append(args,
			row.Id,
			row.ViewId,
			row.Name,
			row.CombineLogic,
			row.Filter,
			row.CreatedBy,
			row.CreatedAt,
			row.UpdatedAt,
			row.DeletedAt,
		)
	}
	_, err := conn.ExecCtx(ctx, queryBuilder.String(), args...)
	return err
}
