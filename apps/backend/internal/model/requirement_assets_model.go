package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ RequirementAssetsModel = (*customRequirementAssetsModel)(nil)

type (
	RequirementAssetsModel interface {
		requirementAssetsModel
		FindByRequirementTaskId(ctx context.Context, requirementTaskId string) ([]*RequirementAssets, error)
		withSession(session sqlx.Session) RequirementAssetsModel
		FindList(ctx context.Context, filter RequirementAssetsFilter, offset, limit int) ([]*RequirementAssets, error)
		Count(ctx context.Context, filter RequirementAssetsFilter) (int64, error)
	}

	RequirementAssetsFilter struct {
		RequirementID      string
		RequirementPhaseID string
		RequirementNodeID  string
		AssetType          string
	}

	customRequirementAssetsModel struct {
		*defaultRequirementAssetsModel
	}
)

func NewRequirementAssetsModel(conn sqlx.SqlConn) RequirementAssetsModel {
	return &customRequirementAssetsModel{
		defaultRequirementAssetsModel: newRequirementAssetsModel(conn),
	}
}

func (m *customRequirementAssetsModel) withSession(session sqlx.Session) RequirementAssetsModel {
	return NewRequirementAssetsModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customRequirementAssetsModel) buildWhere(filter RequirementAssetsFilter) (string, []any) {
	var conditions []string
	var args []any
	idx := 1

	conditions = append(conditions, "deleted_at is null")

	if filter.RequirementID != "" {
		conditions = append(conditions, fmt.Sprintf("requirement_id = $%d", idx))
		args = append(args, filter.RequirementID)
		idx++
	}
	if filter.RequirementPhaseID != "" {
		conditions = append(conditions, fmt.Sprintf("requirement_phase_id = $%d", idx))
		args = append(args, filter.RequirementPhaseID)
		idx++
	}
	if filter.RequirementNodeID != "" {
		conditions = append(conditions, fmt.Sprintf("requirement_node_id = $%d", idx))
		args = append(args, filter.RequirementNodeID)
		idx++
	}
	if filter.AssetType != "" {
		conditions = append(conditions, fmt.Sprintf("asset_type = $%d", idx))
		args = append(args, filter.AssetType)
		idx++
	}

	_ = idx
	return "where " + strings.Join(conditions, " and "), args
}

func (m *customRequirementAssetsModel) FindList(ctx context.Context, filter RequirementAssetsFilter, offset, limit int) ([]*RequirementAssets, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select %s from %s %s order by sort_order asc, created_at desc limit %d offset %d",
		requirementAssetsRows, m.table, where, limit, offset)

	var rows []*RequirementAssets
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementAssetsModel) Count(ctx context.Context, filter RequirementAssetsFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select count(*) from %s %s", m.table, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customRequirementAssetsModel) FindByRequirementTaskId(ctx context.Context, requirementTaskId string) ([]*RequirementAssets, error) {
	query := fmt.Sprintf("select %s from %s where requirement_task_id = $1 and deleted_at is null order by sort_order asc, created_at asc", requirementAssetsRows, m.table)
	var resp []*RequirementAssets
	if err := m.conn.QueryRowsCtx(ctx, &resp, query, requirementTaskId); err != nil {
		return nil, err
	}
	return resp, nil
}
