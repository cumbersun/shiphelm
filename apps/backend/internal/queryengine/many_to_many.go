package queryengine

import (
	"fmt"
	"reflect"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

// ManyToManyIDResolver 一对多绑定表（如 requirement_tags）字段。
//
// 分组：LEFT JOIN 绑定表 + 目标表，Expression 为目标 id，一条记录可落入多个组；无绑定进入空组。
// 筛选：EXISTS / NOT EXISTS（见 BuildFilterSQL），避免 JOIN 放大后 all_not_in / is_empty 语义错误。
type ManyToManyIDResolver struct {
	BindingTable string `json:"bindingTable"`
	BindingAlias string `json:"bindingAlias"`
	OwnerColumn  string `json:"ownerColumn"`
	ValueColumn  string `json:"valueColumn"`
	TargetTable  string `json:"targetTable"`
	TargetAlias  string `json:"targetAlias"`
}

var _ FilterSQLResolver = ManyToManyIDResolver{}

func (r ManyToManyIDResolver) Resolve(ctx ResolveContext) (*ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	bindAlias := strings.TrimSpace(r.BindingAlias)
	if bindAlias == "" {
		bindAlias = "mm_bind"
	}
	targetAlias := strings.TrimSpace(r.TargetAlias)
	if targetAlias == "" {
		targetAlias = bindAlias + "_target"
	}
	return &ResolvedField{
		Expression: fmt.Sprintf("%s.id", targetAlias),
		Joins: []Join{
			{
				Type:  "LEFT",
				Table: r.BindingTable,
				Alias: bindAlias,
				On:    fmt.Sprintf("%s.id = %s.%s AND %s.deleted_at IS NULL", alias, bindAlias, r.OwnerColumn, bindAlias),
			},
			{
				Type:  "LEFT",
				Table: r.TargetTable,
				Alias: targetAlias,
				On:    fmt.Sprintf("%s.%s = %s.id AND %s.deleted_at IS NULL", bindAlias, r.ValueColumn, targetAlias, targetAlias),
			},
		},
	}, nil
}

func (r ManyToManyIDResolver) BuildFilterSQL(ctx ResolveContext, op operator.OperatorType, value any) (string, []any, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	core := fmt.Sprintf(
		"SELECT 1 FROM %s rt_f INNER JOIN %s t_f ON t_f.id = rt_f.%s AND t_f.deleted_at IS NULL WHERE rt_f.%s = %s.id AND rt_f.deleted_at IS NULL",
		r.BindingTable, r.TargetTable, r.ValueColumn, r.OwnerColumn, alias,
	)
	if operator.IsCollectionOperator(op) {
		// Reuse the active binding/target scope, retaining its correlated owner.
		source := strings.Replace(core, "SELECT 1", "SELECT t_f.id::text AS value", 1)
		return BuildCollectionFilterSQL(source, op, value)
	}
	switch op {
	case operator.OpIsEmpty:
		if value != nil {
			return "", nil, fmt.Errorf("is_empty does not accept value")
		}
		return "NOT EXISTS (" + core + ")", nil, nil
	case operator.OpIsNotEmpty:
		if value != nil {
			return "", nil, fmt.Errorf("is_not_empty does not accept value")
		}
		return "EXISTS (" + core + ")", nil, nil
	case operator.OpIn, operator.OpAllNotIn, operator.OpEquals, operator.OpNotEquals:
		ids, err := manyToManyIDs(value)
		if err != nil {
			return "", nil, err
		}
		placeholders := make([]string, 0, len(ids))
		args := make([]any, 0, len(ids))
		for _, id := range ids {
			placeholders = append(placeholders, "?")
			args = append(args, id)
		}
		clause := core + " AND t_f.id IN (" + strings.Join(placeholders, ", ") + ")"
		if op == operator.OpAllNotIn || op == operator.OpNotEquals {
			return "NOT EXISTS (" + clause + ")", args, nil
		}
		return "EXISTS (" + clause + ")", args, nil
	default:
		return "", nil, fmt.Errorf("operator %s not supported by many-to-many field", op)
	}
}

func manyToManyIDs(value any) ([]string, error) {
	if value == nil {
		return nil, fmt.Errorf("in expects non-empty array")
	}
	if s, ok := value.(string); ok {
		id := strings.TrimSpace(s)
		if id == "" {
			return nil, fmt.Errorf("in expects non-empty array")
		}
		return []string{id}, nil
	}
	var raw []any
	if values, ok := value.([]any); ok {
		raw = values
	} else {
		rv := reflect.ValueOf(value)
		if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
			id := strings.TrimSpace(fmt.Sprint(value))
			if id == "" || id == "<nil>" {
				return nil, fmt.Errorf("in expects non-empty array")
			}
			return []string{id}, nil
		}
		raw = make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			raw[i] = rv.Index(i).Interface()
		}
	}
	ids := make([]string, 0, len(raw))
	for _, item := range raw {
		id := strings.TrimSpace(fmt.Sprint(item))
		if id == "" || id == "<nil>" {
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("in expects non-empty array")
	}
	return ids, nil
}
