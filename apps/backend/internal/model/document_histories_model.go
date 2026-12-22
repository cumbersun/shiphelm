package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ DocumentHistoriesModel = (*customDocumentHistoriesModel)(nil)

type (
	DocumentHistoriesModel interface {
		documentHistoriesModel
		withSession(session sqlx.Session) DocumentHistoriesModel
		FindByDocument(ctx context.Context, documentID string, offset, limit int) ([]*DocumentHistories, error)
		CountByDocument(ctx context.Context, documentID string) (int64, error)
	}

	customDocumentHistoriesModel struct {
		*defaultDocumentHistoriesModel
	}
)

func NewDocumentHistoriesModel(conn sqlx.SqlConn) DocumentHistoriesModel {
	return &customDocumentHistoriesModel{
		defaultDocumentHistoriesModel: newDocumentHistoriesModel(conn),
	}
}

func (m *customDocumentHistoriesModel) withSession(session sqlx.Session) DocumentHistoriesModel {
	return NewDocumentHistoriesModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customDocumentHistoriesModel) FindByDocument(ctx context.Context, documentID string, offset, limit int) ([]*DocumentHistories, error) {
	query := fmt.Sprintf("select %s from %s where document_id = $1 and deleted_at is null order by created_at desc limit %d offset %d",
		documentHistoriesRows, m.table, limit, offset)

	var rows []*DocumentHistories
	err := m.conn.QueryRowsCtx(ctx, &rows, query, documentID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customDocumentHistoriesModel) CountByDocument(ctx context.Context, documentID string) (int64, error) {
	conditions := []string{"document_id = $1", "deleted_at is null"}
	query := fmt.Sprintf("select count(*) from %s where %s", m.table, strings.Join(conditions, " and "))

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, documentID)
	if err != nil {
		return 0, err
	}
	return count, nil
}
