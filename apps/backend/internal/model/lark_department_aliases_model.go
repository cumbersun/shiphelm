package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	LarkDepartmentAliasesModel interface {
		FindActiveByKeyword(ctx context.Context, keyword string) ([]*LarkDepartmentAlias, error)
	}

	LarkDepartmentAlias struct {
		Id               string    `db:"id"`
		LarkDepartmentId string    `db:"lark_department_id"`
		DepartmentName   string    `db:"department_name"`
		SortOrder        int64     `db:"sort_order"`
		IsActive         bool      `db:"is_active"`
		CreatedAt        time.Time `db:"created_at"`
		UpdatedAt        time.Time `db:"updated_at"`
	}

	defaultLarkDepartmentAliasesModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

func NewLarkDepartmentAliasesModel(conn sqlx.SqlConn) LarkDepartmentAliasesModel {
	return &defaultLarkDepartmentAliasesModel{
		conn:  conn,
		table: `"lark_department_aliases"`,
	}
}

func (m *defaultLarkDepartmentAliasesModel) FindActiveByKeyword(ctx context.Context, keyword string) ([]*LarkDepartmentAlias, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return []*LarkDepartmentAlias{}, nil
	}
	pat := "%" + escapeILIKEPrefix(keyword) + "%"
	query := fmt.Sprintf(
		`SELECT id, lark_department_id, department_name, sort_order, is_active, created_at, updated_at
		 FROM %s
		 WHERE is_active = true AND department_name ILIKE $1 ESCAPE '~'
		 ORDER BY sort_order ASC, created_at ASC`,
		m.table,
	)
	var rows []*LarkDepartmentAlias
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, pat); err != nil {
		return nil, err
	}
	if rows == nil {
		return []*LarkDepartmentAlias{}, nil
	}
	return rows, nil
}
