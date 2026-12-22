package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// UserRoles 对应表 user_roles（平台维度用户↔角色）。
type UserRoles struct {
	Id        string       `db:"id"`
	UserId    string       `db:"user_id"`
	RoleId    string       `db:"role_id"`
	CreatedAt time.Time    `db:"created_at"`
	UpdatedAt time.Time    `db:"updated_at"`
	DeletedAt sql.NullTime `db:"deleted_at"`
}

// UserActiveRoleRow user_roles 与 roles 联查结果（平台维度绑定）。
type UserActiveRoleRow struct {
	RoleID   string `db:"role_id"`
	RoleKey  string `db:"role_key"`
	RoleName string `db:"role_name"`
}

// UserRolesModel 最小读写，供 userprofile 等复用。
type UserRolesModel interface {
	Insert(ctx context.Context, data *UserRoles) (sql.Result, error)
	// FindActiveRoleIDsByUserID returns role IDs from active user_roles rows without joining roles.
	FindActiveRoleIDsByUserID(ctx context.Context, userID string) ([]string, error)
	FindActiveRoleListByUserID(ctx context.Context, userID string) ([]UserActiveRoleRow, error)
	// ReplaceActiveRoleByUserID replaces every active binding with one role, or clears all bindings when roleID is empty.
	ReplaceActiveRoleByUserID(ctx context.Context, userID, roleID string) error
}

type defaultUserRolesModel struct {
	conn       sqlx.SqlConn
	table      string
	usersTable string
}

func NewUserRolesModel(conn sqlx.SqlConn) UserRolesModel {
	return newUserRolesModel(conn, `"public"."user_roles"`, `"public"."users"`)
}

func newUserRolesModel(conn sqlx.SqlConn, table, usersTable string) UserRolesModel {
	return &defaultUserRolesModel{
		conn:       conn,
		table:      table,
		usersTable: usersTable,
	}
}

func (m *defaultUserRolesModel) Insert(ctx context.Context, data *UserRoles) (sql.Result, error) {
	query := fmt.Sprintf(`insert into %s (id, user_id, role_id) values ($1, $2, $3)`, m.table)
	return m.conn.ExecCtx(ctx, query, data.Id, data.UserId, data.RoleId)
}

func (m *defaultUserRolesModel) FindActiveRoleIDsByUserID(ctx context.Context, userID string) ([]string, error) {
	query := fmt.Sprintf(`select role_id from %s where user_id = $1 and deleted_at is null order by created_at asc`, m.table)
	var rows []struct {
		RoleID string `db:"role_id"`
	}
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, userID); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for i := range rows {
		if s := strings.TrimSpace(rows[i].RoleID); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *defaultUserRolesModel) FindActiveRoleListByUserID(ctx context.Context, userID string) ([]UserActiveRoleRow, error) {
	query := fmt.Sprintf(`
select r.id as role_id, r.role_key as role_key, r.name as role_name
from %s ur
inner join "public"."roles" r on r.id = ur.role_id
where ur.user_id = $1
  and ur.deleted_at is null
  and r.deleted_at is null
  and r.status = 'ACTIVE'
order by r.sort_order asc, r.created_at desc`, m.table)
	var rows []UserActiveRoleRow
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, userID); err != nil {
		return nil, err
	}
	if rows == nil {
		return []UserActiveRoleRow{}, nil
	}
	return rows, nil
}

func (m *defaultUserRolesModel) ReplaceActiveRoleByUserID(ctx context.Context, userID, roleID string) error {
	userID = strings.TrimSpace(userID)
	roleID = strings.TrimSpace(roleID)
	if userID == "" {
		return fmt.Errorf("user id is required")
	}

	return m.conn.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		var lockedUserID string
		if err := session.QueryRowCtx(ctx, &lockedUserID,
			fmt.Sprintf(`select id from %s where id = $1 for update`, m.usersTable), userID); err != nil {
			return err
		}

		var current []struct {
			RoleID string `db:"role_id"`
		}
		query := fmt.Sprintf(`select role_id from %s where user_id = $1 and deleted_at is null order by created_at asc, id asc for update`, m.table)
		if err := session.QueryRowsCtx(ctx, &current, query, userID); err != nil {
			return err
		}
		if roleID != "" && len(current) == 1 && strings.TrimSpace(current[0].RoleID) == roleID {
			return nil
		}
		if len(current) > 0 {
			update := fmt.Sprintf(`update %s set deleted_at = now(), updated_at = now() where user_id = $1 and deleted_at is null`, m.table)
			if _, err := session.ExecCtx(ctx, update, userID); err != nil {
				return err
			}
		}
		if roleID == "" {
			return nil
		}
		insert := fmt.Sprintf(`insert into %s (id, user_id, role_id) values ($1, $2, $3)`, m.table)
		_, err := session.ExecCtx(ctx, insert, uuid.NewString(), userID, roleID)
		return err
	})
}
