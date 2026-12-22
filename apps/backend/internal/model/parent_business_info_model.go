package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ ParentBusinessInfoModel = (*customParentBusinessInfoModel)(nil)

type (
	ParentBusinessInfoModel interface {
		parentBusinessInfoModel
		withSession(session sqlx.Session) ParentBusinessInfoModel
		FindList(ctx context.Context, filter ParentBusinessInfoFilter, offset, limit int) ([]*ParentBusinessInfo, error)
		Count(ctx context.Context, filter ParentBusinessInfoFilter) (int64, error)
		FindByBusinessIds(ctx context.Context, businessIds []string) ([]*ParentBusinessInfo, error)
	}

	ParentBusinessInfoFilter struct {
		BusinessId string
		SpaceId    string
	}

	customParentBusinessInfoModel struct {
		*defaultParentBusinessInfoModel
	}
)

func NewParentBusinessInfoModel(conn sqlx.SqlConn) ParentBusinessInfoModel {
	return &customParentBusinessInfoModel{
		defaultParentBusinessInfoModel: newParentBusinessInfoModel(conn),
	}
}

func (m *customParentBusinessInfoModel) withSession(session sqlx.Session) ParentBusinessInfoModel {
	return NewParentBusinessInfoModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customParentBusinessInfoModel) FindByBusinessIds(ctx context.Context, businessIds []string) ([]*ParentBusinessInfo, error) {
	if len(businessIds) == 0 {
		return []*ParentBusinessInfo{}, nil
	}
	placeholders := make([]string, 0, len(businessIds))
	args := make([]any, 0, len(businessIds))
	for i, id := range businessIds {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where business_id in (%s)",
		parentBusinessInfoRows, m.table, strings.Join(placeholders, ","))

	var rows []*ParentBusinessInfo
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customParentBusinessInfoModel) buildWhere(filter ParentBusinessInfoFilter) (string, []any) {
	var conditions []string
	var args []any
	idx := 1

	if filter.BusinessId != "" {
		conditions = append(conditions, fmt.Sprintf("business_id = $%d", idx))
		args = append(args, filter.BusinessId)
		idx++
	}
	if filter.SpaceId != "" {
		conditions = append(conditions, fmt.Sprintf("space_id = $%d", idx))
		args = append(args, filter.SpaceId)
		idx++
	}

	if len(conditions) == 0 {
		return "", args
	}

	return "where " + strings.Join(conditions, " and "), args
}

func (m *customParentBusinessInfoModel) FindList(ctx context.Context, filter ParentBusinessInfoFilter, offset, limit int) ([]*ParentBusinessInfo, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select %s from %s %s order by date_created desc, id desc limit %d offset %d", parentBusinessInfoRows, m.table, where, limit, offset)

	var rows []*ParentBusinessInfo
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customParentBusinessInfoModel) Count(ctx context.Context, filter ParentBusinessInfoFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select count(*) from %s %s", m.table, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}
