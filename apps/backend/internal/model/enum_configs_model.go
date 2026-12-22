package model

import (
	"context"
	"fmt"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type (
	EnumConfigsModel interface {
		FindByEntityTypeAndKeys(ctx context.Context, entityType string, keys []string, showAll bool) ([]*EnumConfigs, error)
	}

	EnumConfigs struct {
		EntityType string `db:"entity_type"`
		FieldKey   string `db:"field_key"`
		ItemKey    string `db:"item_key"`
		CnValue    string `db:"cn_value"`
		EnValue    string `db:"en_value"`
		SortOrder  int    `db:"sort_order"`
		Active     bool   `db:"active"`
		// IsDefault 标记该项为"从描述里判断不出来时的兜底值"（F13）。
		// 每个 field_key 下最多一项为 true；运营可自行调整，不必改代码发版。
		IsDefault bool `db:"is_default"`
	}

	defaultEnumConfigsModel struct {
		conn  sqlx.SqlConn
		table string
	}
)

func NewEnumConfigsModel(conn sqlx.SqlConn) EnumConfigsModel {
	return &defaultEnumConfigsModel{
		conn:  conn,
		table: `"public"."enum_configs"`,
	}
}

func (m *defaultEnumConfigsModel) FindByEntityTypeAndKeys(ctx context.Context, entityType string, keys []string, showAll bool) ([]*EnumConfigs, error) {
	var query string
	var args []any

	activeClause := "and active = true"
	if showAll {
		activeClause = ""
	}

	if len(keys) > 0 {
		placeholders := placeholdersForRange(2, len(keys))
		args = make([]any, 1+len(keys))
		args[0] = entityType
		for i, k := range keys {
			args[i+1] = k
		}
		query = fmt.Sprintf(
			"select entity_type, field_key, item_key, cn_value, en_value, sort_order, active, is_default from %s where entity_type = $1 and field_key in (%s) %s order by field_key, sort_order",
			m.table,
			placeholders,
			activeClause,
		)
	} else {
		query = fmt.Sprintf("select entity_type, field_key, item_key, cn_value, en_value, sort_order, active, is_default from %s where entity_type = $1 %s order by field_key, sort_order", m.table, activeClause)
		args = []any{entityType}
	}

	var rows []*EnumConfigs
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func placeholdersForRange(start, count int) string {
	ps := make([]string, count)
	for i := 0; i < count; i++ {
		ps[i] = fmt.Sprintf("$%d", start+i)
	}
	result := ""
	for i, p := range ps {
		if i > 0 {
			result += ","
		}
		result += p
	}
	return result
}
