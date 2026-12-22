package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	BugBusinessModel interface {
		Insert(ctx context.Context, data *BugBusiness) error
		DeleteByBugID(ctx context.Context, bugID string) error
		FindBusinessIDs(ctx context.Context, bugID string) ([]string, error)
		BatchFindBusinessIDs(ctx context.Context, bugIDs []string) (map[string][]string, error)
		ReplaceBusinesses(ctx context.Context, bugID string, businessIDs []string) error
	}

	BugBusiness struct {
		BugId      string `db:"bug_id"`
		BusinessId string `db:"business_id"`
	}

	defaultBugBusinessModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

func NewBugBusinessModel(conn sqlx.SqlConn) BugBusinessModel {
	return &defaultBugBusinessModel{
		conn:  conn,
		table: `"public"."bug_business"`,
	}
}

func (m *defaultBugBusinessModel) Insert(ctx context.Context, data *BugBusiness) error {
	query := fmt.Sprintf("insert into %s (bug_id, business_id) values ($1, $2)", m.table)
	_, err := m.conn.ExecCtx(ctx, query, data.BugId, data.BusinessId)
	return err
}

func (m *defaultBugBusinessModel) DeleteByBugID(ctx context.Context, bugID string) error {
	query := fmt.Sprintf("delete from %s where bug_id = $1", m.table)
	_, err := m.conn.ExecCtx(ctx, query, bugID)
	return err
}

func (m *defaultBugBusinessModel) FindBusinessIDs(ctx context.Context, bugID string) ([]string, error) {
	query := fmt.Sprintf("select business_id from %s where bug_id = $1", m.table)
	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, bugID); err != nil {
		return nil, err
	}
	return ids, nil
}

func (m *defaultBugBusinessModel) BatchFindBusinessIDs(ctx context.Context, bugIDs []string) (map[string][]string, error) {
	if len(bugIDs) == 0 {
		return map[string][]string{}, nil
	}
	placeholders := make([]string, len(bugIDs))
	args := make([]any, len(bugIDs))
	for i, id := range bugIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf("select bug_id, business_id from %s where bug_id in (%s) order by bug_id",
		m.table, strings.Join(placeholders, ","))

	type pair struct {
		BugID      string `db:"bug_id"`
		BusinessID string `db:"business_id"`
	}
	var rows []pair
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}

	result := map[string][]string{}
	for _, row := range rows {
		result[row.BugID] = append(result[row.BugID], row.BusinessID)
	}
	return result, nil
}

func (m *defaultBugBusinessModel) ReplaceBusinesses(ctx context.Context, bugID string, businessIDs []string) error {
	// 先删后加
	if err := m.DeleteByBugID(ctx, bugID); err != nil {
		return err
	}
	for _, bizID := range businessIDs {
		if err := m.Insert(ctx, &BugBusiness{BugId: bugID, BusinessId: bizID}); err != nil {
			return err
		}
	}
	return nil
}
