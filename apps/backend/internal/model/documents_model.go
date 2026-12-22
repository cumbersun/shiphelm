package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ DocumentsModel = (*customDocumentsModel)(nil)

type (
	DocumentsModel interface {
		documentsModel
		withSession(session sqlx.Session) DocumentsModel
		FindList(ctx context.Context, filter DocumentsFilter, offset, limit int) ([]*Documents, error)
		Count(ctx context.Context, filter DocumentsFilter) (int64, error)
		FindLatestByDocKey(ctx context.Context, docKey string) (*Documents, error)
	}

	DocumentsFilter struct {
		BizType string
		BizID   string
		DocType string
	}

	customDocumentsModel struct {
		*defaultDocumentsModel
	}
)

func NewDocumentsModel(conn sqlx.SqlConn) DocumentsModel {
	return &customDocumentsModel{
		defaultDocumentsModel: newDocumentsModel(conn),
	}
}

func (m *customDocumentsModel) withSession(session sqlx.Session) DocumentsModel {
	return NewDocumentsModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customDocumentsModel) buildWhere(filter DocumentsFilter) (string, []any) {
	var conditions []string
	var args []any
	idx := 1

	conditions = append(conditions, "deleted_at is null")

	if filter.BizType != "" {
		conditions = append(conditions, fmt.Sprintf("biz_type = $%d", idx))
		args = append(args, filter.BizType)
		idx++
	}
	if filter.BizID != "" {
		conditions = append(conditions, fmt.Sprintf("biz_id = $%d", idx))
		args = append(args, filter.BizID)
		idx++
	}
	if filter.DocType != "" {
		conditions = append(conditions, fmt.Sprintf("doc_type = $%d", idx))
		args = append(args, filter.DocType)
		idx++
	}

	_ = idx
	return "where " + strings.Join(conditions, " and "), args
}

func (m *customDocumentsModel) FindList(ctx context.Context, filter DocumentsFilter, offset, limit int) ([]*Documents, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select %s from %s %s order by created_at desc limit %d offset %d",
		documentsRows, m.table, where, limit, offset)

	var rows []*Documents
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customDocumentsModel) Count(ctx context.Context, filter DocumentsFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select count(*) from %s %s", m.table, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customDocumentsModel) FindLatestByDocKey(ctx context.Context, docKey string) (*Documents, error) {
	query := fmt.Sprintf("select %s from %s where doc_key = $1 and deleted_at is null order by version_no desc limit 1", documentsRows, m.table)

	var row Documents
	err := m.conn.QueryRowCtx(ctx, &row, query, docKey)
	switch err {
	case nil:
		return &row, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}
