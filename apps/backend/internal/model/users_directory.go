package model

import (
	"context"
	"fmt"
	"strings"
)

// DirectoryUsersParams filters for GET /api/users directory listing.
// RoleID takes precedence over RoleKey when RoleID is non-empty.
type DirectoryUsersParams struct {
	Status          string
	RoleID          string
	RoleKey         string
	UserID          string
	Keyword         string
	KeywordExact    bool
	KeywordContains bool
	Offset          int
	Limit           int // <=0 means no LIMIT clause (caller uses Count then passes total)
	SpaceIDs        []string
}

// UserDirectoryRow is one user row plus aggregated roles JSON (text).
type UserDirectoryRow struct {
	Users
	RolesJSON string `db:"roles_json"`
}

func escapeILIKEPrefix(s string) string {
	s = strings.ReplaceAll(s, `~`, `~~`)
	s = strings.ReplaceAll(s, `%`, `~%`)
	s = strings.ReplaceAll(s, `_`, `~_`)
	return s
}

func (m *customUsersModel) buildDirectoryWhere(p DirectoryUsersParams) (string, []any) {
	var parts []string
	var args []any
	idx := 1

	parts = append(parts, "u.deleted_at is null")

	if st := strings.TrimSpace(p.Status); st != "" {
		parts = append(parts, fmt.Sprintf("u.status = $%d", idx))
		args = append(args, st)
		idx++
	}

	if uid := strings.TrimSpace(p.UserID); uid != "" {
		parts = append(parts, fmt.Sprintf("u.id = $%d", idx))
		args = append(args, uid)
		idx++
	}

	if len(p.SpaceIDs) > 0 {
		placeholders := make([]string, 0, len(p.SpaceIDs))
		for _, raw := range p.SpaceIDs {
			sid := strings.TrimSpace(raw)
			if sid == "" {
				continue
			}
			placeholders = append(placeholders, fmt.Sprintf("$%d", idx))
			args = append(args, sid)
			idx++
		}
		if len(placeholders) > 0 {
			parts = append(parts, fmt.Sprintf(`exists (
				select 1 from user_group_members ugm
				inner join user_groups ug on ug.id = ugm.user_group_id and ug.deleted_at is null
				where ugm.user_id = u.id and ugm.deleted_at is null
				and ug.space_id in (%s))`, strings.Join(placeholders, ",")))
		}
	}

	if kw := strings.TrimSpace(p.Keyword); kw != "" {
		if p.KeywordExact {
			userPat := escapeILIKEPrefix(kw)
			parts = append(parts, fmt.Sprintf(`(u.username ilike $%d escape '~' or u.user_key ilike $%d escape '~')`, idx, idx+1))
			args = append(args, userPat, userPat)
			idx += 2
		} else {
			// Public directory uses a left prefix; Agent entity resolution requests
			// literal substring matching so it can avoid loading the whole directory.
			userPat := escapeILIKEPrefix(kw) + "%"
			if p.KeywordContains {
				userPat = "%" + escapeILIKEPrefix(kw) + "%"
			}
			departmentPat := "%" + escapeILIKEPrefix(kw) + "%"
			parts = append(parts, fmt.Sprintf(`(u.username ilike $%d escape '~' or u.user_key ilike $%d escape '~' or coalesce(u.department, '') ilike $%d escape '~')`, idx, idx+1, idx+2))
			args = append(args, userPat, userPat, departmentPat)
			idx += 3
		}
	}

	if rid := strings.TrimSpace(p.RoleID); rid != "" {
		parts = append(parts, fmt.Sprintf(`exists (
			select 1 from user_roles ur
			inner join roles r on r.id = ur.role_id and r.deleted_at is null
			where ur.user_id = u.id and ur.deleted_at is null
			and r.id = $%d)`, idx))
		args = append(args, rid)
		idx++
	} else if rk := strings.TrimSpace(p.RoleKey); rk != "" {
		parts = append(parts, fmt.Sprintf(`exists (
			select 1 from user_roles ur
			inner join roles r on r.id = ur.role_id and r.deleted_at is null
			where ur.user_id = u.id and ur.deleted_at is null
			and r.role_key = $%d)`, idx))
		args = append(args, rk)
		idx++
	}

	return "where " + strings.Join(parts, " and "), args
}

const userDirectorySelectCols = `u.id, u.user_key, u.username, u.avatar_url, u.department, u.status, u.last_login_at, u.created_at, u.updated_at, u.created_by, u.updated_by, u.deleted_at, u.extra`

const userDirectoryRolesSubquery = `(select coalesce(json_agg(
	json_build_object('roleId', r.id::text, 'roleKey', r.role_key)
	order by r.sort_order, r.role_key), '[]'::json)::text
	from user_roles ur
	inner join roles r on r.id = ur.role_id and r.deleted_at is null
	where ur.user_id = u.id and ur.deleted_at is null)`

// CountDirectoryUsers counts users matching directory filters (distinct u.id).
func (m *customUsersModel) CountDirectoryUsers(ctx context.Context, p DirectoryUsersParams) (int64, error) {
	where, args := m.buildDirectoryWhere(p)
	q := fmt.Sprintf("select count(*)::bigint from users u %s", where)
	var n int64
	if err := m.conn.QueryRowCtx(ctx, &n, q, args...); err != nil {
		return 0, err
	}
	return n, nil
}

// FindDirectoryUsers returns users with roles_json; Limit<=0 omits LIMIT (return all matches).
func (m *customUsersModel) FindDirectoryUsers(ctx context.Context, p DirectoryUsersParams) ([]*UserDirectoryRow, error) {
	where, args := m.buildDirectoryWhere(p)
	q := fmt.Sprintf(
		"select %s, %s as roles_json from users u %s order by u.created_at desc",
		userDirectorySelectCols, userDirectoryRolesSubquery, where,
	)
	if p.Limit > 0 {
		idx := len(args) + 1
		q += fmt.Sprintf(" limit $%d offset $%d", idx, idx+1)
		args = append(args, p.Limit, p.Offset)
	}

	var rows []*UserDirectoryRow
	if err := m.conn.QueryRowsCtx(ctx, &rows, q, args...); err != nil {
		return nil, err
	}
	if rows == nil {
		return []*UserDirectoryRow{}, nil
	}
	return rows, nil
}
