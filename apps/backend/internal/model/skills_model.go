package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ SkillsModel = (*customSkillsModel)(nil)

type (
	SkillsModel interface {
		skillsModel
		withSession(session sqlx.Session) SkillsModel
		FindList(ctx context.Context, filter SkillsFilter, offset, limit int) ([]*Skills, error)
		Count(ctx context.Context, filter SkillsFilter) (int64, error)
		UpdateVisibility(ctx context.Context, skillID, visibility string) error
		UpdateStatus(ctx context.Context, skillID, status string) error
		UpdateFields(ctx context.Context, skillID string, fields map[string]any) error
	}

	SkillsFilter struct {
		Status     string
		Category   string
		Visibility string
		CreatedBy  string
		SpaceID    string
	}

	customSkillsModel struct {
		*defaultSkillsModel
	}
)

func NewSkillsModel(conn sqlx.SqlConn) SkillsModel {
	return &customSkillsModel{
		defaultSkillsModel: newSkillsModel(conn),
	}
}

func (m *customSkillsModel) withSession(session sqlx.Session) SkillsModel {
	return NewSkillsModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customSkillsModel) FindOneBySkillKey(ctx context.Context, skillKey string) (*Skills, error) {
	var resp Skills
	query := fmt.Sprintf("select %s from %s where skill_key = $1 and deleted_at is null limit 1", skillsRows, m.table)
	err := m.conn.QueryRowCtx(ctx, &resp, query, strings.TrimSpace(skillKey))
	switch err {
	case nil:
		return &resp, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customSkillsModel) buildWhere(filter SkillsFilter) (string, []any) {
	var conditions []string
	var args []any
	idx := 1

	conditions = append(conditions, "deleted_at is null")

	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("status = $%d", idx))
		args = append(args, filter.Status)
		idx++
	}
	if filter.Category != "" {
		conditions = append(conditions, fmt.Sprintf("category = $%d", idx))
		args = append(args, filter.Category)
		idx++
	}
	if filter.Visibility != "" {
		conditions = append(conditions, fmt.Sprintf("visibility = $%d", idx))
		args = append(args, filter.Visibility)
		idx++
	}
	if filter.CreatedBy != "" {
		conditions = append(conditions, fmt.Sprintf("created_by = $%d", idx))
		args = append(args, filter.CreatedBy)
		idx++
	}
	if filter.SpaceID != "" {
		conditions = append(conditions, fmt.Sprintf("space_id = $%d", idx))
		args = append(args, filter.SpaceID)
		idx++
	}

	_ = idx
	return "where " + strings.Join(conditions, " and "), args
}

func (m *customSkillsModel) FindList(ctx context.Context, filter SkillsFilter, offset, limit int) ([]*Skills, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select %s from %s %s order by created_at desc limit %d offset %d",
		skillsRows, m.table, where, limit, offset)

	var rows []*Skills
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customSkillsModel) Count(ctx context.Context, filter SkillsFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select count(*) from %s %s", m.table, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customSkillsModel) UpdateVisibility(ctx context.Context, skillID, visibility string) error {
	query := fmt.Sprintf("update %s set visibility = $1, updated_at = now() where id = $2 and deleted_at is null", m.table)
	_, err := m.conn.ExecCtx(ctx, query, visibility, skillID)
	return err
}

func (m *customSkillsModel) UpdateStatus(ctx context.Context, skillID, status string) error {
	query := fmt.Sprintf("update %s set status = $1, updated_at = now() where id = $2 and deleted_at is null", m.table)
	_, err := m.conn.ExecCtx(ctx, query, status, skillID)
	return err
}

func (m *customSkillsModel) UpdateFields(ctx context.Context, skillID string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	setClauses := make([]string, 0, len(fields)+1)
	args := make([]any, 0, len(fields)+1)
	idx := 1
	for col, val := range fields {
		setClauses = append(setClauses, fmt.Sprintf("%s = $%d", col, idx))
		args = append(args, val)
		idx++
	}
	setClauses = append(setClauses, "updated_at = now()")
	args = append(args, skillID)
	query := fmt.Sprintf("update %s set %s where id = $%d and deleted_at is null", m.table, strings.Join(setClauses, ", "), idx)
	_, err := m.conn.ExecCtx(ctx, query, args...)
	return err
}
