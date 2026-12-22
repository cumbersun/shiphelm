package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// Notification projections are request-local read models. Editing and other
// callers keep the existing full-row model methods.
func notificationPermissionRows[T any](ctx context.Context, conn sqlx.SqlConn, table, columns string, ids []string) ([]*T, error) {
	rows := []*T{}
	if len(ids) == 0 {
		return rows, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf("select %s from %s where id in (%s) and deleted_at is null", columns, table, strings.Join(placeholders, ","))
	if err := conn.QueryRowsPartialCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}
func (m *customRequirementsModel) FindNotificationPermissionRows(ctx context.Context, ids []string) ([]*Requirements, error) {
	return notificationPermissionRows[Requirements](ctx, m.conn, m.table, "id, business_id, lead_business_id, project_id", ids)
}
func (m *customWorkItemsModel) FindNotificationPermissionRows(ctx context.Context, ids []string) ([]*WorkItems, error) {
	return notificationPermissionRows[WorkItems](ctx, m.conn, m.table, "id, requirement_id, assignee_user_id, created_by", ids)
}
func (m *customBugsModel) FindNotificationPermissionRows(ctx context.Context, ids []string) ([]*Bugs, error) {
	return notificationPermissionRows[Bugs](ctx, m.conn, m.table, "id, requirement_id, project_id, primary_business_id", ids)
}
func (m *customProjectsModel) FindNotificationPermissionRows(ctx context.Context, ids []string) ([]*Projects, error) {
	return notificationPermissionRows[Projects](ctx, m.conn, m.table, "id, owner_user_id", ids)
}

// Display projections include every field used by the shared live permission
// checks and notification hydration, excluding descriptions and other big data.
func (m *customRequirementsModel) FindNotificationDisplayRows(ctx context.Context, ids []string) ([]*Requirements, error) {
	return notificationPermissionRows[Requirements](ctx, m.conn, m.table, "id, business_id, lead_business_id, project_id, title, requirement_no", ids)
}
func (m *customBugsModel) FindNotificationDisplayRows(ctx context.Context, ids []string) ([]*Bugs, error) {
	return notificationPermissionRows[Bugs](ctx, m.conn, m.table, "id, requirement_id, project_id, primary_business_id, assignee_user_id, title, bug_no", ids)
}
func (m *customProjectsModel) FindNotificationDisplayRows(ctx context.Context, ids []string) ([]*Projects, error) {
	return notificationPermissionRows[Projects](ctx, m.conn, m.table, "id, owner_user_id, name, project_key", ids)
}

type notificationTaskRow struct {
	WorkItems
	WorkItemNo sql.NullString `db:"work_item_no"`
}

func (m *customWorkItemsModel) FindNotificationTaskRows(ctx context.Context, ids []string) ([]*WorkItems, map[string]string, error) {
	rows, err := notificationPermissionRows[notificationTaskRow](ctx, m.conn, m.table, "id, requirement_id, assignee_user_id, created_by, title, work_item_no", ids)
	if err != nil {
		return nil, nil, err
	}
	tasks := make([]*WorkItems, 0, len(rows))
	numbers := make(map[string]string, len(rows))
	for _, row := range rows {
		tasks = append(tasks, &row.WorkItems)
		numbers[row.Id] = strings.TrimSpace(row.WorkItemNo.String)
	}
	return tasks, numbers, nil
}
