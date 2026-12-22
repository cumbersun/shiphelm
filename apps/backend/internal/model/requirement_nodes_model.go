package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ RequirementNodesModel = (*customRequirementNodesModel)(nil)

type (
	RequirementNodesModel interface {
		requirementNodesModel
		withSession(session sqlx.Session) RequirementNodesModel
		FindByPhase(ctx context.Context, phaseID string) ([]*RequirementNodes, error)
		FindByPhases(ctx context.Context, phaseIDs []string) ([]*RequirementNodes, error)
		FindByRequirements(ctx context.Context, requirementIDs []string) ([]*RequirementNodes, error)
		FindByRequirement(ctx context.Context, requirementID string) ([]*RequirementNodes, error)
		FindByPhaseAndSortOrderLessThan(ctx context.Context, phaseID string, sortOrder int64) ([]*RequirementNodes, error)
		UpdateRuntimeFields(ctx context.Context, data *RequirementNodes) error
		UpdateDefinitionFields(ctx context.Context, data *RequirementNodes) error
		UpdateRollbackMark(ctx context.Context, id string, mark sql.NullString) error
		FindByIDs(ctx context.Context, ids []string) ([]*RequirementNodes, error)
	}

	customRequirementNodesModel struct {
		*defaultRequirementNodesModel
	}
)

func NewRequirementNodesModel(conn sqlx.SqlConn) RequirementNodesModel {
	return &customRequirementNodesModel{
		defaultRequirementNodesModel: newRequirementNodesModel(conn),
	}
}

func (m *customRequirementNodesModel) withSession(session sqlx.Session) RequirementNodesModel {
	return NewRequirementNodesModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customRequirementNodesModel) FindByIDs(ctx context.Context, ids []string) ([]*RequirementNodes, error) {
	if len(ids) == 0 {
		return []*RequirementNodes{}, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where id in (%s) and deleted_at is null order by requirement_id asc, sort_order asc",
		requirementNodesRows, m.table, strings.Join(placeholders, ","))

	var rows []*RequirementNodes
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementNodesModel) FindByPhase(ctx context.Context, phaseID string) ([]*RequirementNodes, error) {
	query := fmt.Sprintf("select %s from %s where requirement_phase_id = $1 and deleted_at is null order by sort_order asc",
		requirementNodesRows, m.table)

	var rows []*RequirementNodes
	err := m.conn.QueryRowsCtx(ctx, &rows, query, phaseID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementNodesModel) FindByPhases(ctx context.Context, phaseIDs []string) ([]*RequirementNodes, error) {
	if len(phaseIDs) == 0 {
		return []*RequirementNodes{}, nil
	}
	placeholders := make([]string, 0, len(phaseIDs))
	args := make([]any, 0, len(phaseIDs))
	for i, id := range phaseIDs {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where requirement_phase_id in (%s) and deleted_at is null order by requirement_phase_id asc, sort_order asc",
		requirementNodesRows, m.table, strings.Join(placeholders, ","))

	var rows []*RequirementNodes
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementNodesModel) FindByRequirements(ctx context.Context, requirementIDs []string) ([]*RequirementNodes, error) {
	if len(requirementIDs) == 0 {
		return []*RequirementNodes{}, nil
	}
	placeholders := make([]string, 0, len(requirementIDs))
	args := make([]any, 0, len(requirementIDs))
	for i, id := range requirementIDs {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where requirement_id in (%s) and deleted_at is null order by requirement_id asc, sort_order asc",
		requirementNodesRows, m.table, strings.Join(placeholders, ","))

	var rows []*RequirementNodes
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementNodesModel) UpdateRuntimeFields(ctx context.Context, data *RequirementNodes) error {
	query := fmt.Sprintf(`update %s set assignee_user_id = $2, skill_id = $3, status = $4, planned_start_at = $5, planned_end_at = $6, estimate_days = $7, started_at = $8, completed_at = $9, updated_at = $10, updated_by = $11, extra = $12, rollback_mark_type = $13 where id = $1`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, data.Id, data.AssigneeUserId, data.SkillId, data.Status, data.PlannedStartAt, data.PlannedEndAt, data.EstimateDays, data.StartedAt, data.CompletedAt, data.UpdatedAt, data.UpdatedBy, data.Extra, data.RollbackMarkType)
	return err
}

// UpdateDefinitionFields 更新节点定义字段（模板同步场景），并正确写入 updated_at。
// 生成的 Update() 方法不写 updated_at，凡涉及定义字段更新均应走此方法。
func (m *customRequirementNodesModel) UpdateDefinitionFields(ctx context.Context, data *RequirementNodes) error {
	query := fmt.Sprintf(`update %s set requirement_phase_id = $2, role_id = $3, skill_id = $4, node_code = $5, title = $6, description = $7, node_type = $8, status = $9, sort_order = $10, can_skip = $11, skip_task_generation = $12, input_context = $13, output_summary = $14, extra = $15, updated_at = $16, updated_by = $17, started_at = $18, completed_at = $19 where id = $1`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, data.Id, data.RequirementPhaseId, data.RoleId, data.SkillId, data.NodeCode, data.Title, data.Description, data.NodeType, data.Status, data.SortOrder, data.CanSkip, data.SkipTaskGeneration, data.InputContext, data.OutputSummary, data.Extra, data.UpdatedAt, data.UpdatedBy, data.StartedAt, data.CompletedAt)
	return err
}

func (m *customRequirementNodesModel) FindByRequirement(ctx context.Context, requirementID string) ([]*RequirementNodes, error) {
	query := fmt.Sprintf("select %s from %s where requirement_id = $1 and deleted_at is null order by requirement_phase_id asc, sort_order asc",
		requirementNodesRows, m.table)

	var rows []*RequirementNodes
	err := m.conn.QueryRowsCtx(ctx, &rows, query, requirementID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementNodesModel) FindByPhaseAndSortOrderLessThan(ctx context.Context, phaseID string, sortOrder int64) ([]*RequirementNodes, error) {
	query := fmt.Sprintf("select %s from %s where requirement_phase_id = $1 and sort_order < $2 and deleted_at is null order by sort_order asc",
		requirementNodesRows, m.table)

	var rows []*RequirementNodes
	err := m.conn.QueryRowsCtx(ctx, &rows, query, phaseID, sortOrder)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementNodesModel) UpdateRollbackMark(ctx context.Context, id string, mark sql.NullString) error {
	query := fmt.Sprintf(`update %s set rollback_mark_type = $2, updated_at = now() where id = $1`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, id, mark)
	return err
}
