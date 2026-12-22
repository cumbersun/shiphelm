package model

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/rolecatalog"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// roleResolveCandidates 从飞书展示名拆出可能匹配 roles 的 token（整串 + 按 - _ / 空白分段）。
func roleResolveCandidates(displayName string) []string {
	dn := strings.TrimSpace(displayName)
	if dn == "" {
		return nil
	}
	repl := strings.NewReplacer("-", " ", "_", " ", "/", " ")
	parts := strings.Fields(repl.Replace(dn))
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	add(dn)
	for _, p := range parts {
		add(p)
	}
	return out
}

var _ RolesModel = (*customRolesModel)(nil)

type (
	RolesModel interface {
		rolesModel
		withSession(session sqlx.Session) RolesModel
		FindList(ctx context.Context, filter RolesFilter, offset, limit int) ([]*Roles, error)
		Count(ctx context.Context, filter RolesFilter) (int64, error)
		FindByIDs(ctx context.Context, ids []string) ([]*Roles, error)
		// FindActiveRoleIDsResolvedByDisplayName 按展示名解析角色：先按资源池 PRD 规范别名，再按候选顺序返回匹配角色 id。
		FindActiveRoleIDsResolvedByDisplayName(ctx context.Context, displayName string) ([]string, error)
	}

	RolesFilter struct {
		Status string
	}

	customRolesModel struct {
		*defaultRolesModel
	}
)

func NewRolesModel(conn sqlx.SqlConn) RolesModel {
	return &customRolesModel{
		defaultRolesModel: newRolesModel(conn),
	}
}

func (m *customRolesModel) withSession(session sqlx.Session) RolesModel {
	return NewRolesModel(sqlx.NewSqlConnFromSession(session))
}

func (m *customRolesModel) buildWhere(filter RolesFilter) (string, []any) {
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

func (m *customRolesModel) FindList(ctx context.Context, filter RolesFilter, offset, limit int) ([]*Roles, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select %s from %s %s order by sort_order asc, created_at desc limit %d offset %d",
		rolesRows, m.table, where, limit, offset)

	var rows []*Roles
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRolesModel) Count(ctx context.Context, filter RolesFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf("select count(*) from %s %s", m.table, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customRolesModel) FindActiveRoleIDsResolvedByDisplayName(ctx context.Context, displayName string) ([]string, error) {
	rawCandidates := roleResolveCandidates(displayName)
	if len(rawCandidates) == 0 {
		return nil, nil
	}
	candidates := rolecatalog.CanonicalizeCandidates(rawCandidates)
	seen := make(map[string]struct{})
	out := make([]string, 0, len(candidates))
	q := fmt.Sprintf(`select id from %s where deleted_at is null and status = 'ACTIVE' and (
		lower(trim(role_key)) = lower(trim($1))
		or lower(trim(name)) = lower(trim($1))
	) order by sort_order asc, created_at desc, id asc`, m.table)
	for _, c := range candidates {
		var rows []struct {
			Id string `db:"id"`
		}
		if err := m.conn.QueryRowsCtx(ctx, &rows, q, c); err != nil {
			return nil, err
		}
		for i := range rows {
			id := strings.TrimSpace(rows[i].Id)
			if id == "" {
				continue
			}
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out, nil
}

func (m *customRolesModel) FindByIDs(ctx context.Context, ids []string) ([]*Roles, error) {
	if len(ids) == 0 {
		return []*Roles{}, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where id in (%s) and deleted_at is null order by sort_order asc, created_at desc",
		rolesRows, m.table, strings.Join(placeholders, ","))

	var rows []*Roles
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}
