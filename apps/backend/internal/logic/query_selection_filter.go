package logic

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"strings"
)

const selectionSourceAlias = "selection_source"

// Keep the dynamic token in saved filters; resolve it only in the authenticated
// query context, including predicates inside related entities.
func (l *SearchQueryLogic) resolveCurrentUserFilterValue(value any) (any, error) {
	if token, ok := value.(string); ok && strings.TrimSpace(token) == "$current_user" {
		id, err := NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("current user filter requires authentication")
		}
		return id, nil
	}
	switch values := value.(type) {
	case []string:
		items := make([]any, len(values))
		for i, item := range values {
			items[i] = item
		}
		return l.resolveCurrentUserFilterValue(items)
	case []any:
		items := make([]any, len(values))
		for i, item := range values {
			resolved, err := l.resolveCurrentUserFilterValue(item)
			if err != nil {
				return nil, err
			}
			items[i] = resolved
		}
		return items, nil
	}
	return value, nil
}

func selectionPositiveOperator(op operator.OperatorType) (operator.OperatorType, bool) {
	switch op {
	case operator.OpNotEquals:
		return operator.OpEquals, true
	case operator.OpAllNotIn:
		return operator.OpIn, true
	case operator.OpIsEmpty:
		return operator.OpIsNotEmpty, true
	}
	return op, false
}

func selectionExistsSQL(resource queryengine.Resource, joins []queryengine.Join, predicate string, args []any, negative bool) (string, []any, error) {
	var from strings.Builder
	from.WriteString(resource.Table + " " + selectionSourceAlias)
	for _, join := range joins {
		from.WriteString(" " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On)
	}
	sql := fmt.Sprintf("EXISTS (SELECT 1 FROM %s WHERE %s.id = %s.id AND (%s))", from.String(), selectionSourceAlias, resource.Alias, predicate)
	if negative {
		sql = "NOT " + sql
	}
	return sql, args, nil
}

func buildJoinedUserSelection(resource queryengine.Resource, resolver queryengine.FieldResolver, op operator.OperatorType, value any) (string, []any, error) {
	resolved, err := resolver.Resolve(queryengine.ResolveContext{ResourceAlias: selectionSourceAlias})
	if err != nil {
		return "", nil, err
	}
	if operator.IsCollectionOperator(op) {
		return queryengine.BuildCollectionFilterSQL(selectionValuesSQL(resource, resolved.Joins, resolved.Expression), op, value)
	}
	positive, negative := selectionPositiveOperator(op)
	valid := "NULLIF(btrim(CAST(" + resolved.Expression + " AS text)), '') IS NOT NULL"
	predicate := valid
	var args []any
	if positive != operator.OpIsNotEmpty {
		impl, ok := operator.GetOperator(positive)
		if !ok {
			return "", nil, fmt.Errorf("unsupported selection operator")
		}
		match, values, e := impl.Build(resolved.Expression, value)
		if e != nil {
			return "", nil, e
		}
		predicate = valid + " AND (" + match + ")"
		args = values
	}
	return selectionExistsSQL(resource, resolved.Joins, predicate, args, negative)
}
func buildJoinedBusinessSelection(resource queryengine.Resource, resolver queryengine.BusinessHierarchyResolver, op operator.OperatorType, value any) (string, []any, error) {
	if operator.IsCollectionOperator(op) {
		ctx := queryengine.ResolveContext{ResourceAlias: selectionSourceAlias}
		_, leaf, base, joins, err := businessHierarchyIDExprs(resolver, ctx)
		if err != nil {
			return "", nil, err
		}
		resolved, err := resolver.Resolve(ctx)
		if err != nil {
			return "", nil, err
		}
		expr := "CASE WHEN " + resolved.Expression + " IS NOT NULL THEN COALESCE(" + leaf + ", " + base + ") END"
		return queryengine.BuildCollectionFilterSQL(selectionValuesSQL(resource, joins, expr), op, value)
	}

	positive, negative := selectionPositiveOperator(op)
	predicate, args, joins, err := buildBusinessHierarchyCondition(resolver, positive, value, queryengine.ResolveContext{ResourceAlias: selectionSourceAlias})
	if err != nil {
		return "", nil, err
	}
	return selectionExistsSQL(resource, joins, predicate, args, negative)
}

func selectionValuesSQL(resource queryengine.Resource, joins []queryengine.Join, expr string) string {
	from := resource.Table + " " + selectionSourceAlias
	for _, join := range joins {
		from += " " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On
	}
	return "SELECT NULLIF(btrim(CAST(" + expr + " AS text)), '') AS value FROM " + from + " WHERE " + selectionSourceAlias + ".id = " + resource.Alias + ".id"
}
