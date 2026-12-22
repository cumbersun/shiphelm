package model

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	QueryViewModel interface {
		Insert(ctx context.Context, data *QueryView) (sql.Result, error)
		CreateWithMembers(ctx context.Context, view *QueryView, members []*QueryViewMembers) error
		// CreateWithMembersAndQuickFilters 在同一事务写入新视图、成员与快捷筛选（另存为）。
		CreateWithMembersAndQuickFilters(ctx context.Context, view *QueryView, members []*QueryViewMembers, quickFilters []*QueryViewQuickFilter) error
		FindOne(ctx context.Context, id string) (*QueryView, error)
		List(ctx context.Context, filter QueryViewListFilter) ([]*QueryView, int64, error)
		Update(ctx context.Context, data *QueryView) (sql.Result, error)
		// UpdateFilterOnly 仅回写 filter，不更新 updated_at（视图 filter dicts 懒迁移用）。
		UpdateFilterOnly(ctx context.Context, id, expectedFilterJSON, filterJSON string) (bool, error)
		UpdateWithMembers(ctx context.Context, data *QueryView, members []*QueryViewMembers) error
		SoftDelete(ctx context.Context, id string, now time.Time) (sql.Result, error)
	}

	defaultQueryViewModel struct {
		conn  sqlx.SqlConn
		table string
	}

	QueryView struct {
		Id         string         `db:"id"`
		Name       string         `db:"name"`
		Entity     string         `db:"entity"`
		Scope      string         `db:"scope"`
		Visibility string         `db:"visibility"`
		SpaceId    sql.NullString `db:"space_id"`
		Filter     string         `db:"filter"`
		GroupBy    string         `db:"group_by"`
		Sort       string         `db:"sort"`
		Columns    string         `db:"columns"`
		FixedLeft  string         `db:"fixed_left"`
		PageSize   int            `db:"page_size"`
		CreatedBy  string         `db:"created_by"`
		CreatedAt  time.Time      `db:"created_at"`
		UpdatedAt  time.Time      `db:"updated_at"`
		DeletedAt  sql.NullTime   `db:"deleted_at"`
	}

	QueryViewListFilter struct {
		Entity          string
		ExcludedEntity  string
		Scope           string
		SpaceID         string
		PersonalOwnerID string
		CreatedBy       string
		ReadableOwnerID string
		ReadableViewIDs []string
		HiddenViewIDs   []string
		Keyword         string
		PinnedByUserID  string
		Page            int
		PageSize        int
	}
)

const userViewPinsTable = `"public"."user_view_pins"`

const queryViewMembersTable = `"public"."query_view_members"`

func NewQueryViewModel(conn sqlx.SqlConn) QueryViewModel {
	return &defaultQueryViewModel{
		conn:  conn,
		table: `"public"."query_views"`,
	}
}

func (m *defaultQueryViewModel) Insert(ctx context.Context, data *QueryView) (sql.Result, error) {
	query := fmt.Sprintf(`insert into %s (
		id, name, entity, scope, visibility, space_id,
		filter, group_by, sort, columns, page_size,
		created_by, created_at, updated_at, deleted_at, fixed_left
	) values (
		$1, $2, $3, $4, $5, $6,
		$7::jsonb, $8::jsonb, $9::jsonb, $10::jsonb, $11,
		$12, $13, $14, $15, coalesce(nullif($16, '')::jsonb, 'null'::jsonb)
	)`, m.table)
	return m.conn.ExecCtx(
		ctx,
		query,
		data.Id,
		data.Name,
		data.Entity,
		data.Scope,
		data.Visibility,
		data.SpaceId,
		data.Filter,
		data.GroupBy,
		data.Sort,
		data.Columns,
		data.PageSize,
		data.CreatedBy,
		data.CreatedAt,
		data.UpdatedAt,
		data.DeletedAt,
		data.FixedLeft,
	)
}

func (m *defaultQueryViewModel) CreateWithMembers(ctx context.Context, view *QueryView, members []*QueryViewMembers) error {
	if view == nil {
		return fmt.Errorf("view is required")
	}
	return m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		conn := sqlx.NewSqlConnFromSession(session)
		if err := insertQueryViewWithConn(ctx, conn, m.table, view); err != nil {
			return err
		}
		if err := batchInsertQueryViewMembersWithConn(ctx, conn, members); err != nil {
			return err
		}
		return nil
	})
}

func (m *defaultQueryViewModel) CreateWithMembersAndQuickFilters(
	ctx context.Context,
	view *QueryView,
	members []*QueryViewMembers,
	quickFilters []*QueryViewQuickFilter,
) error {
	if view == nil {
		return fmt.Errorf("view is required")
	}
	return m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		conn := sqlx.NewSqlConnFromSession(session)
		if err := insertQueryViewWithConn(ctx, conn, m.table, view); err != nil {
			return err
		}
		if err := batchInsertQueryViewMembersWithConn(ctx, conn, members); err != nil {
			return err
		}
		if err := batchInsertQueryViewQuickFiltersWithConn(ctx, conn, quickFilters); err != nil {
			return err
		}
		return nil
	})
}

func (m *defaultQueryViewModel) UpdateWithMembers(ctx context.Context, data *QueryView, members []*QueryViewMembers) error {
	if data == nil {
		return fmt.Errorf("view is required")
	}
	now := time.Now().UTC()
	return m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		conn := sqlx.NewSqlConnFromSession(session)
		if err := updateQueryViewWithConn(ctx, conn, m.table, data); err != nil {
			return err
		}
		if err := softDeleteQueryViewMembersWithConn(ctx, conn, data.Id, now); err != nil {
			return err
		}
		if err := batchInsertQueryViewMembersWithConn(ctx, conn, members); err != nil {
			return err
		}
		return nil
	})
}

func (m *defaultQueryViewModel) FindOne(ctx context.Context, id string) (*QueryView, error) {
	query := fmt.Sprintf(`select
		id, name, entity, scope, visibility, space_id,
		filter::text as filter,
		group_by::text as group_by,
		sort::text as sort,
		columns::text as columns,
		fixed_left::text as fixed_left,
		page_size,
		created_by, created_at, updated_at, deleted_at
	from %s
	where id = $1 and deleted_at is null
	limit 1`, m.table)
	var out QueryView
	if err := m.conn.QueryRowCtx(ctx, &out, query, strings.TrimSpace(id)); err != nil {
		if err == sqlx.ErrNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &out, nil
}

func (m *defaultQueryViewModel) List(ctx context.Context, filter QueryViewListFilter) ([]*QueryView, int64, error) {
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	offset := (page - 1) * pageSize

	pinnedUserID := strings.TrimSpace(filter.PinnedByUserID)
	countWhereSQL, countArgs := buildQueryViewListWhere(filter)
	var listQuery string
	listArgs := countArgs
	if pinnedUserID != "" {
		whereSQL, args := buildQueryViewListWhereWithAlias(filter, "qv")
		pinArgIdx := len(args) + 1
		listQuery = fmt.Sprintf(`select
		qv.id, qv.name, qv.entity, qv.scope, qv.visibility, qv.space_id,
		qv.filter::text as filter,
		qv.group_by::text as group_by,
		qv.sort::text as sort,
		qv.columns::text as columns,
		qv.fixed_left::text as fixed_left,
		qv.page_size,
		qv.created_by, qv.created_at, qv.updated_at, qv.deleted_at
	from %s qv
	left join %s uvp on uvp.view_id = qv.id and uvp.user_id = $%d
	%s
	order by (uvp.pinned_at is not null) desc, uvp.pinned_at desc nulls last, qv.updated_at desc
	limit %d offset %d`, m.table, userViewPinsTable, pinArgIdx, whereSQL, pageSize, offset)
		listArgs = append(args, pinnedUserID)
	} else {
		listQuery = fmt.Sprintf(`select
		id, name, entity, scope, visibility, space_id,
		filter::text as filter,
		group_by::text as group_by,
		sort::text as sort,
		columns::text as columns,
		fixed_left::text as fixed_left,
		page_size,
		created_by, created_at, updated_at, deleted_at
	from %s
	%s
	order by updated_at desc
	limit %d offset %d`, m.table, countWhereSQL, pageSize, offset)
	}

	var list []*QueryView
	if err := m.conn.QueryRowsCtx(ctx, &list, listQuery, listArgs...); err != nil {
		return nil, 0, err
	}

	countQuery := fmt.Sprintf("select count(*) from %s %s", m.table, countWhereSQL)
	var total int64
	if err := m.conn.QueryRowCtx(ctx, &total, countQuery, countArgs...); err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (m *defaultQueryViewModel) UpdateFilterOnly(ctx context.Context, id, expectedFilterJSON, filterJSON string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, fmt.Errorf("id is required")
	}
	query := fmt.Sprintf(`update %s set filter = $3::jsonb where id = $1 and deleted_at is null and filter = $2::jsonb`, m.table)
	result, err := m.conn.ExecCtx(ctx, query, id, expectedFilterJSON, filterJSON)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (m *defaultQueryViewModel) Update(ctx context.Context, data *QueryView) (sql.Result, error) {
	query := fmt.Sprintf(`update %s set
		name = $2,
		entity = $3,
		scope = $4,
		visibility = $5,
		space_id = $6,
		filter = $7::jsonb,
		group_by = $8::jsonb,
		sort = $9::jsonb,
		columns = $10::jsonb,
		page_size = $11,
		updated_at = $12,
		fixed_left = coalesce(nullif($13, '')::jsonb, 'null'::jsonb)
	where id = $1 and deleted_at is null`, m.table)
	return m.conn.ExecCtx(
		ctx,
		query,
		data.Id,
		data.Name,
		data.Entity,
		data.Scope,
		data.Visibility,
		data.SpaceId,
		data.Filter,
		data.GroupBy,
		data.Sort,
		data.Columns,
		data.PageSize,
		data.UpdatedAt,
		data.FixedLeft,
	)
}

func (m *defaultQueryViewModel) SoftDelete(ctx context.Context, id string, now time.Time) (sql.Result, error) {
	query := fmt.Sprintf(`update %s set deleted_at = $2, updated_at = $2 where id = $1 and deleted_at is null`, m.table)
	return m.conn.ExecCtx(ctx, query, strings.TrimSpace(id), now)
}

func buildQueryViewListWhere(filter QueryViewListFilter) (string, []any) {
	return buildQueryViewListWhereWithAlias(filter, "")
}

func buildQueryViewListWhereWithAlias(filter QueryViewListFilter, alias string) (string, []any) {
	qualify := func(column string) string {
		if alias == "" {
			return column
		}
		return alias + "." + column
	}

	conditions := make([]string, 0, 4)
	args := make([]any, 0, 3)
	idx := 1

	conditions = append(conditions, qualify("deleted_at")+" is null")
	if len(filter.HiddenViewIDs) > 0 {
		placeholders := []string{}
		for _, id := range filter.HiddenViewIDs {
			placeholders = append(placeholders, fmt.Sprintf("$%d", idx))
			args = append(args, id)
			idx++
		}
		conditions = append(conditions, fmt.Sprintf("%s NOT IN (%s)", qualify("id"), strings.Join(placeholders, ",")))
	}

	if entity := strings.TrimSpace(filter.Entity); entity != "" {
		conditions = append(conditions, fmt.Sprintf("%s = $%d", qualify("entity"), idx))
		args = append(args, entity)
		idx++
	}
	if excludedEntity := strings.TrimSpace(filter.ExcludedEntity); excludedEntity != "" {
		conditions = append(conditions, fmt.Sprintf("%s <> $%d", qualify("entity"), idx))
		args = append(args, excludedEntity)
		idx++
	}
	if spaceID := strings.TrimSpace(filter.SpaceID); spaceID != "" {
		conditions = append(conditions, fmt.Sprintf("%s = $%d", qualify("space_id"), idx))
		args = append(args, spaceID)
		idx++
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		conditions = append(conditions, fmt.Sprintf("%s ILIKE $%d", qualify("name"), idx))
		args = append(args, "%"+keyword+"%")
		idx++
	}
	if personalOwnerID := strings.TrimSpace(filter.PersonalOwnerID); personalOwnerID != "" {
		parts := []string{qualify("scope") + " <> 'personal'", fmt.Sprintf("%s = $%d", qualify("created_by"), idx)}
		args = append(args, personalOwnerID)
		idx++
		placeholders := []string{}
		for _, id := range filter.ReadableViewIDs {
			if strings.TrimSpace(id) == "" {
				continue
			}
			placeholders = append(placeholders, fmt.Sprintf("$%d", idx))
			args = append(args, id)
			idx++
		}
		if len(placeholders) > 0 {
			parts = append(parts, fmt.Sprintf("%s in (%s)", qualify("id"), strings.Join(placeholders, ",")))
		}
		conditions = append(conditions, "("+strings.Join(parts, " OR ")+")")
	}
	if createdBy := strings.TrimSpace(filter.CreatedBy); createdBy != "" {
		// tab=mine 模式：严格只查当前用户创建的视图。
		conditions = append(conditions, fmt.Sprintf("%s = $%d", qualify("created_by"), idx))
		args = append(args, createdBy)
		idx++
	} else if strings.TrimSpace(filter.ReadableOwnerID) != "" {
		// 默认模式：当前用户可读的视图集合（创建人 OR 公开 OR 显式授权）。
		//
		// 分支键必须是 ReadableOwnerID 而不是 len(ReadableViewIDs)：后者为空只说明这个人
		// 没被**显式授权**过任何视图（零授权的普通用户是常态），不代表他什么都不该看见。
		// 按集合长度开关整段条件，会让这类用户退化成「无可见性过滤」——该空间下所有人的
		// 私有视图全部可见。2026-09 安全扫描（低危）正是用一个零授权账号无参调用
		// codrive.view.query 拿到全量视图列表的。
		// 集合为空时只少拼 `id in (...)` 这一段，下面的 idPlaceholders 判空已经处理了。
		readableParts := make([]string, 0, 3)
		readableParts = append(readableParts, fmt.Sprintf("%s = $%d", qualify("created_by"), idx))
		args = append(args, filter.ReadableOwnerID)
		idx++
		readableParts = append(readableParts, qualify("visibility")+" = 'all'")

		idPlaceholders := make([]string, 0, len(filter.ReadableViewIDs))
		for _, viewID := range filter.ReadableViewIDs {
			viewID = strings.TrimSpace(viewID)
			if viewID == "" {
				continue
			}
			idPlaceholders = append(idPlaceholders, fmt.Sprintf("$%d", idx))
			args = append(args, viewID)
			idx++
		}
		if len(idPlaceholders) > 0 {
			readableParts = append(readableParts, fmt.Sprintf("%s in (%s)", qualify("id"), strings.Join(idPlaceholders, ",")))
		}

		conditions = append(conditions, "("+strings.Join(readableParts, " OR ")+")")
	}

	return "where " + strings.Join(conditions, " and "), args
}

func insertQueryViewWithConn(ctx context.Context, conn sqlx.SqlConn, table string, data *QueryView) error {
	query := fmt.Sprintf(`insert into %s (
		id, name, entity, scope, visibility, space_id,
		filter, group_by, sort, columns, page_size,
		created_by, created_at, updated_at, deleted_at, fixed_left
	) values (
		$1, $2, $3, $4, $5, $6,
		$7::jsonb, $8::jsonb, $9::jsonb, $10::jsonb, $11,
		$12, $13, $14, $15, coalesce(nullif($16, '')::jsonb, 'null'::jsonb)
	)`, table)
	_, err := conn.ExecCtx(
		ctx,
		query,
		data.Id,
		data.Name,
		data.Entity,
		data.Scope,
		data.Visibility,
		data.SpaceId,
		data.Filter,
		data.GroupBy,
		data.Sort,
		data.Columns,
		data.PageSize,
		data.CreatedBy,
		data.CreatedAt,
		data.UpdatedAt,
		data.DeletedAt,
		data.FixedLeft,
	)
	return err
}

func updateQueryViewWithConn(ctx context.Context, conn sqlx.SqlConn, table string, data *QueryView) error {
	query := fmt.Sprintf(`update %s set
		name = $2,
		entity = $3,
		scope = $4,
		visibility = $5,
		space_id = $6,
		filter = $7::jsonb,
		group_by = $8::jsonb,
		sort = $9::jsonb,
		columns = $10::jsonb,
		page_size = $11,
		updated_at = $12,
		fixed_left = coalesce(nullif($13, '')::jsonb, 'null'::jsonb)
	where id = $1 and deleted_at is null`, table)
	_, err := conn.ExecCtx(
		ctx,
		query,
		data.Id,
		data.Name,
		data.Entity,
		data.Scope,
		data.Visibility,
		data.SpaceId,
		data.Filter,
		data.GroupBy,
		data.Sort,
		data.Columns,
		data.PageSize,
		data.UpdatedAt,
		data.FixedLeft,
	)
	return err
}

func softDeleteQueryViewMembersWithConn(ctx context.Context, conn sqlx.SqlConn, viewID string, now time.Time) error {
	query := `update ` + queryViewMembersTable + ` set deleted_at = $2 where view_id = $1 and deleted_at is null`
	_, err := conn.ExecCtx(ctx, query, strings.TrimSpace(viewID), now)
	return err
}

func batchInsertQueryViewMembersWithConn(ctx context.Context, conn sqlx.SqlConn, members []*QueryViewMembers) error {
	if len(members) == 0 {
		return nil
	}

	var queryBuilder strings.Builder
	queryBuilder.WriteString(`insert into ` + queryViewMembersTable + ` (
		id, view_id, user_id, group_id, permission,
		created_at, created_by, updated_by, deleted_at
	) values `)

	args := make([]any, 0, len(members)*9)
	placeholder := 1
	for i, member := range members {
		if i > 0 {
			queryBuilder.WriteString(",")
		}
		queryBuilder.WriteString("(")
		for col := 0; col < 9; col++ {
			if col > 0 {
				queryBuilder.WriteString(",")
			}
			queryBuilder.WriteString("$")
			queryBuilder.WriteString(strconv.Itoa(placeholder))
			placeholder++
		}
		queryBuilder.WriteString(")")

		args = append(args,
			member.Id,
			member.ViewId,
			member.UserId,
			member.GroupId,
			member.Permission,
			member.CreatedAt,
			member.CreatedBy,
			member.UpdatedBy,
			member.DeletedAt,
		)
	}

	_, err := conn.ExecCtx(ctx, queryBuilder.String(), args...)
	return err
}
