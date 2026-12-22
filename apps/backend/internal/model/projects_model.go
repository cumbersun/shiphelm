package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ ProjectsModel = (*customProjectsModel)(nil)

type (
	ProjectsModel interface {
		projectsModel
		withSession(session sqlx.Session) ProjectsModel
		FindList(ctx context.Context, filter ProjectsFilter, offset, limit int) ([]*Projects, error)
		Count(ctx context.Context, filter ProjectsFilter) (int64, error)
		// GetSpaceIDByProjectID 通过项目 ID 查询空间 ID
		GetSpaceIDByProjectID(ctx context.Context, projectID string) (string, error)
		FindByIDs(ctx context.Context, ids []string) ([]*Projects, error)
	}

	ProjectsFilter struct {
		Status string
	}

	customProjectsModel struct {
		*defaultProjectsModel
	}
)

func NewProjectsModel(conn sqlx.SqlConn) ProjectsModel {
	return &customProjectsModel{
		defaultProjectsModel: newProjectsModel(conn),
	}
}

func (m *customProjectsModel) withSession(session sqlx.Session) ProjectsModel {
	return NewProjectsModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customProjectsModel) FindByIDs(ctx context.Context, ids []string) ([]*Projects, error) {
	if len(ids) == 0 {
		return []*Projects{}, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where id in (%s) and deleted_at is null order by created_at desc",
		projectsRows, m.table, strings.Join(placeholders, ","))

	var rows []*Projects
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customProjectsModel) buildWhere(filter ProjectsFilter) (string, []any) {
	var conditions []string
	var args []any
	idx := 1

	conditions = append(conditions, "deleted_at is null")

	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("status = $%d", idx))
		args = append(args, filter.Status)
		idx++
	}

	_ = idx
	return "where " + strings.Join(conditions, " and "), args
}

func (m *customProjectsModel) FindList(ctx context.Context, filter ProjectsFilter, offset, limit int) ([]*Projects, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select %s from %s %s order by created_at desc limit %d offset %d",
		projectsRows, m.table, where, limit, offset)

	var rows []*Projects
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customProjectsModel) Count(ctx context.Context, filter ProjectsFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select count(*) from %s %s", m.table, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customProjectsModel) GetSpaceIDByProjectID(ctx context.Context, projectID string) (string, error) {
	var spaceID string
	query := fmt.Sprintf("select space_id from %s where id = $1 and deleted_at is null", m.table)
	err := m.conn.QueryRowCtx(ctx, &spaceID, query, projectID)
	if err != nil {
		return "", err
	}
	return spaceID, nil
}
