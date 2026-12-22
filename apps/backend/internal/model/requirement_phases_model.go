package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ RequirementPhasesModel = (*customRequirementPhasesModel)(nil)

type (
	RequirementPhasesModel interface {
		requirementPhasesModel
		withSession(session sqlx.Session) RequirementPhasesModel
		FindByRequirement(ctx context.Context, requirementID string) ([]*RequirementPhases, error)
		FindByRequirements(ctx context.Context, requirementIDs []string) ([]*RequirementPhases, error)
		FindByRequirementAndOrderLessThan(ctx context.Context, requirementID string, phaseOrder int64) ([]*RequirementPhases, error)
	}

	customRequirementPhasesModel struct {
		*defaultRequirementPhasesModel
	}
)

func NewRequirementPhasesModel(conn sqlx.SqlConn) RequirementPhasesModel {
	return &customRequirementPhasesModel{
		defaultRequirementPhasesModel: newRequirementPhasesModel(conn),
	}
}

func (m *customRequirementPhasesModel) withSession(session sqlx.Session) RequirementPhasesModel {
	return NewRequirementPhasesModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customRequirementPhasesModel) FindByRequirement(ctx context.Context, requirementID string) ([]*RequirementPhases, error) {
	query := fmt.Sprintf("select %s from %s where requirement_id = $1 and deleted_at is null order by phase_order asc",
		requirementPhasesRows, m.table)

	var rows []*RequirementPhases
	err := m.conn.QueryRowsCtx(ctx, &rows, query, requirementID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementPhasesModel) FindByRequirements(ctx context.Context, requirementIDs []string) ([]*RequirementPhases, error) {
	if len(requirementIDs) == 0 {
		return []*RequirementPhases{}, nil
	}
	placeholders := make([]string, 0, len(requirementIDs))
	args := make([]any, 0, len(requirementIDs))
	for i, id := range requirementIDs {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where requirement_id in (%s) and deleted_at is null order by requirement_id asc, phase_order asc",
		requirementPhasesRows, m.table, strings.Join(placeholders, ","))

	var rows []*RequirementPhases
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementPhasesModel) FindByRequirementAndOrderLessThan(ctx context.Context, requirementID string, phaseOrder int64) ([]*RequirementPhases, error) {
	query := fmt.Sprintf("select %s from %s where requirement_id = $1 and phase_order < $2 and deleted_at is null order by phase_order asc",
		requirementPhasesRows, m.table)

	var rows []*RequirementPhases
	err := m.conn.QueryRowsCtx(ctx, &rows, query, requirementID, phaseOrder)
	if err != nil {
		return nil, err
	}
	return rows, nil
}
