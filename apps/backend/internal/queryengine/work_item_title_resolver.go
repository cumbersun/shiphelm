/*
 * @file internal/queryengine/work_item_title_resolver.go
 * @module query-views
 * @description 名称筛选兼容历史编号搜索与精确条件，空值按名称本身判断。
 * @owner hankin
 */
package queryengine

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

// WorkItemTitleResolver retains legacy title+number search and sorting, while
// exact predicates also accept the plain title; empty checks only inspect it.
type WorkItemTitleResolver struct {
	DefaultAlias string
	NumberColumn string
	// NumberPrefix/NumberWidth 用于编号列只存序号的实体（如 mission 存 141、展示 MIS-0141）：
	// 模糊搜索按展示编号匹配，与接口返回的格式保持一致。
	NumberPrefix string
	NumberWidth  int
}

func (r WorkItemTitleResolver) alias(ctx ResolveContext) string {
	if ctx.ResourceAlias != "" {
		return ctx.ResourceAlias
	}
	return r.DefaultAlias
}
func (r WorkItemTitleResolver) Resolve(ctx ResolveContext) (*ResolvedField, error) {
	alias := r.alias(ctx)
	return &ResolvedField{Expression: fmt.Sprintf("COALESCE(%s.title || ' ' || %s.%s, %s.title)", alias, alias, r.NumberColumn, alias)}, nil
}

// ResolveGroup groups equal titles together; legacy search/sort still include the number.
func (r WorkItemTitleResolver) ResolveGroup(ctx ResolveContext) (*ResolvedField, error) {
	return &ResolvedField{Expression: r.alias(ctx) + ".title"}, nil
}

// displayedNumber mirrors the API formatting: digits-only values get the
// prefix and are zero-padded (never truncated); other values stay as stored.
func (r WorkItemTitleResolver) displayedNumber(alias string) string {
	column := alias + "." + r.NumberColumn
	if r.NumberPrefix == "" {
		return column
	}
	padded := column
	if r.NumberWidth > 0 {
		padded = fmt.Sprintf("CASE WHEN length(%s) >= %d THEN %s ELSE lpad(%s, %d, '0') END", column, r.NumberWidth, column, column, r.NumberWidth)
	}
	return fmt.Sprintf("CASE WHEN %s ~ '^[0-9]+$' THEN '%s' || %s ELSE %s END", column, r.NumberPrefix, padded, column)
}

func (r WorkItemTitleResolver) BuildFilterSQL(ctx ResolveContext, op operator.OperatorType, value any) (string, []any, error) {
	build, ok := operator.GetOperator(op)
	if !ok {
		return "", nil, fmt.Errorf("unsupported title operator %s", op)
	}
	expression := r.alias(ctx) + ".title"
	if op == operator.OpContains || op == operator.OpNotContains {
		alias := r.alias(ctx)
		expression = fmt.Sprintf("COALESCE(%s.title || ' ' || %s, %s.title)", alias, r.displayedNumber(alias), alias)
	}
	predicate, args, err := build.Build(expression, value)
	if err != nil {
		return "", nil, err
	}
	if op == operator.OpEquals || op == operator.OpNotEquals {
		resolved, err := r.Resolve(ctx)
		if err != nil {
			return "", nil, err
		}
		legacyPredicate, legacyArgs, err := build.Build(resolved.Expression, value)
		if err != nil {
			return "", nil, err
		}
		conjunction := " OR "
		if op == operator.OpNotEquals {
			conjunction = " AND "
		}
		// Previously saved title+number exact values must continue to match.
		return "(" + predicate + conjunction + legacyPredicate + ")", append(args, legacyArgs...), nil
	}
	return predicate, args, nil
}
