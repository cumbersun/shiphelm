package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ RequirementTasksModel = (*customRequirementTasksModel)(nil)

type (
	RequirementTasksModel interface {
		requirementTasksModel
		UpdateTaskRuntime(ctx context.Context, data *RequirementTasks) error
		UpdateWorkItemID(ctx context.Context, id, workItemID string) error
		FindByNodeAndAssignee(ctx context.Context, nodeID, assigneeUserID string) ([]*RequirementTasks, error)
		FindByWorkItemID(ctx context.Context, workItemID string) ([]*RequirementTasks, error)
		withSession(session sqlx.Session) RequirementTasksModel
		FindList(ctx context.Context, filter RequirementTasksFilter, offset, limit int) ([]*RequirementTasks, error)
		Count(ctx context.Context, filter RequirementTasksFilter) (int64, error)
	}

	RequirementTasksFilter struct {
		RequirementID     string
		RequirementNodeID string
		Status            string
	}

	customRequirementTasksModel struct {
		*defaultRequirementTasksModel
	}
)

func NewRequirementTasksModel(conn sqlx.SqlConn) RequirementTasksModel {
	return &customRequirementTasksModel{
		defaultRequirementTasksModel: newRequirementTasksModel(conn),
	}
}

func (m *customRequirementTasksModel) withSession(session sqlx.Session) RequirementTasksModel {
	return NewRequirementTasksModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customRequirementTasksModel) buildWhere(filter RequirementTasksFilter) (string, []any) {
	var conditions []string
	var args []any
	idx := 1

	conditions = append(conditions, "deleted_at is null")

	if filter.RequirementID != "" {
		conditions = append(conditions, fmt.Sprintf("requirement_id = $%d", idx))
		args = append(args, filter.RequirementID)
		idx++
	}
	if filter.RequirementNodeID != "" {
		conditions = append(conditions, fmt.Sprintf("requirement_node_id = $%d", idx))
		args = append(args, filter.RequirementNodeID)
		idx++
	}
	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("status = $%d", idx))
		args = append(args, filter.Status)
		idx++
	}

	_ = idx
	return "where " + strings.Join(conditions, " and "), args
}

func (m *customRequirementTasksModel) FindList(ctx context.Context, filter RequirementTasksFilter, offset, limit int) ([]*RequirementTasks, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select %s from %s %s order by created_at desc limit %d offset %d",
		requirementTasksRows, m.table, where, limit, offset)

	var rows []*RequirementTasks
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementTasksModel) Count(ctx context.Context, filter RequirementTasksFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select count(*) from %s %s", m.table, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customRequirementTasksModel) UpdateTaskRuntime(ctx context.Context, data *RequirementTasks) error {
	query := fmt.Sprintf(`
update %s
set result_summary = $2,
    generated_material = $3,
    status = $4,
    external_run_id = $5,
    started_at = $6,
    finished_at = $7,
    duration_ms = $8,
    error_message = $9,
    updated_by = $10,
    deleted_at = $11,
    extra = $12,
    updated_at = now()
where id = $1
`, m.table)

	_, err := m.conn.ExecCtx(
		ctx,
		query,
		data.Id,
		data.ResultSummary,
		data.GeneratedMaterial,
		data.Status,
		data.ExternalRunId,
		data.StartedAt,
		data.FinishedAt,
		data.DurationMs,
		data.ErrorMessage,
		data.UpdatedBy,
		data.DeletedAt,
		data.Extra,
	)
	return err
}

func (m *customRequirementTasksModel) UpdateWorkItemID(ctx context.Context, id, workItemID string) error {
	query := fmt.Sprintf(`update %s set work_item_id = $2, updated_at = now() where id = $1 and deleted_at is null`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, id, workItemID)
	return err
}

func (m *customRequirementTasksModel) FindByNodeAndAssignee(ctx context.Context, nodeID, assigneeUserID string) ([]*RequirementTasks, error) {
	query := fmt.Sprintf(`select %s from %s where requirement_node_id = $1 and assignee_user_id = $2 and deleted_at is null order by created_at desc`,
		requirementTasksRows, m.table)
	var rows []*RequirementTasks
	err := m.conn.QueryRowsCtx(ctx, &rows, query, nodeID, assigneeUserID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementTasksModel) FindByWorkItemID(ctx context.Context, workItemID string) ([]*RequirementTasks, error) {
	query := fmt.Sprintf(`select %s from %s where work_item_id = $1 and deleted_at is null order by created_at desc`,
		requirementTasksRows, m.table)
	var rows []*RequirementTasks
	err := m.conn.QueryRowsCtx(ctx, &rows, query, workItemID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}
