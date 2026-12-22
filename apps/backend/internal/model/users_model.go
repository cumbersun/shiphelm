package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ UsersModel = (*customUsersModel)(nil)

type (
	UsersModel interface {
		usersModel
		withSession(session sqlx.Session) UsersModel
		FindList(ctx context.Context, filter UsersFilter, offset, limit int) ([]*Users, error)
		Count(ctx context.Context, filter UsersFilter) (int64, error)
		FindByIDs(ctx context.Context, ids []string) ([]*Users, error)
		FindByUserKeys(ctx context.Context, keys []string) ([]*Users, error)
		FindOneByUserKeyFold(ctx context.Context, userKey string) (*Users, error)
		FindAvatarSyncCandidates(ctx context.Context, limit int) ([]*Users, error)
		CountDirectoryUsers(ctx context.Context, params DirectoryUsersParams) (int64, error)
		FindDirectoryUsers(ctx context.Context, params DirectoryUsersParams) ([]*UserDirectoryRow, error)
	}

	UsersFilter struct {
		Status string
	}

	customUsersModel struct {
		*defaultUsersModel
	}
)

func NewUsersModel(conn sqlx.SqlConn) UsersModel {
	return &customUsersModel{
		defaultUsersModel: newUsersModel(conn),
	}
}

func (m *customUsersModel) withSession(session sqlx.Session) UsersModel {
	return NewUsersModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customUsersModel) buildWhere(filter UsersFilter) (string, []any) {
	var conditions []string
	var args []any
	idx := 1

	conditions = append(conditions, "deleted_at is null")

	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("status = $%d", idx))
		args = append(args, filter.Status)
		idx++
	}

	_ = idx
	return "where " + strings.Join(conditions, " and "), args
}

func (m *customUsersModel) FindList(ctx context.Context, filter UsersFilter, offset, limit int) ([]*Users, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select %s from %s %s order by created_at desc limit %d offset %d",
		usersRows, m.table, where, limit, offset)

	var rows []*Users
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customUsersModel) Count(ctx context.Context, filter UsersFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select count(*) from %s %s", m.table, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customUsersModel) FindOneByUserKeyFold(ctx context.Context, userKey string) (*Users, error) {
	var resp Users
	query := fmt.Sprintf("select %s from %s where LOWER(user_key) = LOWER($1) order by case when user_key = $1 then 0 else 1 end limit 1", usersRows, m.table)
	err := m.conn.QueryRowCtx(ctx, &resp, query, userKey)
	switch err {
	case nil:
		return &resp, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customUsersModel) FindByUserKeys(ctx context.Context, keys []string) ([]*Users, error) {
	if len(keys) == 0 {
		return []*Users{}, nil
	}
	seen := make(map[string]struct{}, len(keys))
	deduped := make([]string, 0, len(keys))
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		deduped = append(deduped, k)
	}
	if len(deduped) == 0 {
		return []*Users{}, nil
	}

	// 将 key 按是否为合法 UUID 分组，避免非 UUID 字符串（如 userKey "Jecky-WBE"）
	// 被 PostgreSQL 放入 id IN (...) 时触发 22P02 invalid_input_syntax_for_type_uuid。
	var textKeys, uuidKeys []string
	for _, k := range deduped {
		if _, err := uuid.Parse(k); err == nil {
			uuidKeys = append(uuidKeys, k)
		} else {
			textKeys = append(textKeys, k)
		}
	}

	var conditions []string
	var args []any
	idx := 1

	// user_key / username 用 LOWER 做大小写不敏感匹配，让 userKey "Steve-RD-FE" 也能匹配 "steve-rd-fe"。
	allPlaceholders := make([]string, len(deduped))
	lowerPlaceholders := make([]string, len(deduped))
	for i, k := range deduped {
		allPlaceholders[i] = fmt.Sprintf("$%d", idx)
		lowerPlaceholders[i] = fmt.Sprintf("LOWER($%d)", idx)
		args = append(args, k)
		idx++
	}
	conditions = append(conditions,
		fmt.Sprintf("LOWER(user_key) in (%s)", strings.Join(lowerPlaceholders, ",")),
		fmt.Sprintf("LOWER(username) in (%s)", strings.Join(lowerPlaceholders, ",")),
	)

	// id 列仅用合法 UUID key 匹配，避免 PG 类型转换报错
	if len(uuidKeys) > 0 {
		idPlaceholders := make([]string, len(uuidKeys))
		for i, k := range uuidKeys {
			idPlaceholders[i] = fmt.Sprintf("$%d", idx)
			args = append(args, k)
			idx++
		}
		conditions = append(conditions, fmt.Sprintf("id in (%s)", strings.Join(idPlaceholders, ",")))
	}

	query := fmt.Sprintf("select %s from %s where (%s) and deleted_at is null",
		usersRows, m.table, strings.Join(conditions, " or "))

	var rows []*Users
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customUsersModel) FindByIDs(ctx context.Context, ids []string) ([]*Users, error) {
	if len(ids) == 0 {
		return []*Users{}, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where id in (%s) and deleted_at is null order by created_at desc",
		usersRows, m.table, strings.Join(placeholders, ","))

	var rows []*Users
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customUsersModel) FindAvatarSyncCandidates(ctx context.Context, limit int) ([]*Users, error) {
	if limit <= 0 {
		return []*Users{}, nil
	}
	query := fmt.Sprintf("select %s from %s where deleted_at is null and status = 'ACTIVE' and coalesce(trim(user_key), '') <> '' and (avatar_url is null or trim(avatar_url) = '') order by updated_at asc limit %d", usersRows, m.table, limit)
	var rows []*Users
	if err := m.conn.QueryRowsCtx(ctx, &rows, query); err != nil {
		return nil, err
	}
	return rows, nil
}
