package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	BugWorkItemsModel interface {
		Link(ctx context.Context, bugID, workItemID string) error
		Unlink(ctx context.Context, bugID, workItemID string) error
		FindWorkItemIDs(ctx context.Context, bugID string) ([]string, error)
		FindAllWorkItems(ctx context.Context, bugID string) ([]string, error)
		FindWorkItemIDsByAssignee(ctx context.Context, bugID, assigneeUserID string) ([]string, error)
		BatchFindWorkItemIDs(ctx context.Context, bugIDs []string) (map[string][]string, error)
		DeleteByBugID(ctx context.Context, bugID string) error
		FindBugIDByWorkItemID(ctx context.Context, workItemID string) (string, error)
	}

	BugWorkItem struct {
		BugId      string `db:"bug_id"`
		WorkItemId string `db:"work_item_id"`
	}

	defaultBugWorkItemsModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

func NewBugWorkItemsModel(conn sqlx.SqlConn) BugWorkItemsModel {
	return &defaultBugWorkItemsModel{
		conn:  conn,
		table: `"public"."bug_work_items"`,
	}
}

func (m *defaultBugWorkItemsModel) Link(ctx context.Context, bugID, workItemID string) error {
	query := fmt.Sprintf("insert into %s (bug_id, work_item_id) values ($1, $2)", m.table)
	_, err := m.conn.ExecCtx(ctx, query, bugID, workItemID)
	return err
}

func (m *defaultBugWorkItemsModel) Unlink(ctx context.Context, bugID, workItemID string) error {
	query := fmt.Sprintf("delete from %s where bug_id = $1 and work_item_id = $2", m.table)
	_, err := m.conn.ExecCtx(ctx, query, bugID, workItemID)
	return err
}

func (m *defaultBugWorkItemsModel) FindWorkItemIDs(ctx context.Context, bugID string) ([]string, error) {
	query := fmt.Sprintf(`select bwi.work_item_id from %s bwi
		join "public"."work_items" wi on wi.id = bwi.work_item_id
		where bwi.bug_id = $1 and wi.deleted_at IS NULL`, m.table)
	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, bugID); err != nil {
		return nil, err
	}
	return ids, nil
}

// FindAllWorkItems 返回 bug 关联的所有 work_item ID（含已软删的）。
func (m *defaultBugWorkItemsModel) FindAllWorkItems(ctx context.Context, bugID string) ([]string, error) {
	query := fmt.Sprintf(`select bwi.work_item_id from %s bwi
		join "public"."work_items" wi on wi.id = bwi.work_item_id
		where bwi.bug_id = $1`, m.table)
	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, bugID); err != nil {
		return nil, err
	}
	return ids, nil
}

func (m *defaultBugWorkItemsModel) FindWorkItemIDsByAssignee(ctx context.Context, bugID, assigneeUserID string) ([]string, error) {
	query := fmt.Sprintf(`select wi.id from %s bwi
		join "public"."work_items" wi on wi.id = bwi.work_item_id
		where bwi.bug_id = $1 and wi.assignee_user_id = $2 and wi.deleted_at IS NULL`, m.table)
	var ids []string
	if err := m.conn.QueryRowsCtx(ctx, &ids, query, bugID, assigneeUserID); err != nil {
		return nil, err
	}
	return ids, nil
}

func (m *defaultBugWorkItemsModel) BatchFindWorkItemIDs(ctx context.Context, bugIDs []string) (map[string][]string, error) {
	if len(bugIDs) == 0 {
		return map[string][]string{}, nil
	}
	placeholders := make([]string, len(bugIDs))
	args := make([]any, len(bugIDs))
	for i, id := range bugIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf(`select bwi.bug_id, bwi.work_item_id from %s bwi
		join "public"."work_items" wi on wi.id = bwi.work_item_id
		where bwi.bug_id in (%s) and wi.deleted_at IS NULL`,
		m.table, strings.Join(placeholders, ","))

	type pair struct {
		BugID      string `db:"bug_id"`
		WorkItemId string `db:"work_item_id"`
	}
	var rows []pair
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}

	result := map[string][]string{}
	for _, row := range rows {
		result[row.BugID] = append(result[row.BugID], row.WorkItemId)
	}
	return result, nil
}

func (m *defaultBugWorkItemsModel) DeleteByBugID(ctx context.Context, bugID string) error {
	query := fmt.Sprintf("delete from %s where bug_id = $1", m.table)
	_, err := m.conn.ExecCtx(ctx, query, bugID)
	return err
}

func (m *defaultBugWorkItemsModel) FindBugIDByWorkItemID(ctx context.Context, workItemID string) (string, error) {
	query := fmt.Sprintf(`select bwi.bug_id from %s bwi where bwi.work_item_id = $1`, m.table)
	var bugID string
	if err := m.conn.QueryRowCtx(ctx, &bugID, query, workItemID); err != nil {
		if err == sqlx.ErrNotFound {
			return "", nil
		}
		return "", err
	}
	return bugID, nil
}
