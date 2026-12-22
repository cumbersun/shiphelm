package feedback

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"github.com/google/uuid"
)

// Keep scalar names for the list and sorting; filtering matches any current
// handler, rather than comparing the concatenated names of all handlers.
type CurrentAssigneesResolver struct{}

func (CurrentAssigneesResolver) Resolve(queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	return &queryengine.ResolvedField{Expression: CurrentAssigneesExpression}, nil
}

func (CurrentAssigneesResolver) BuildFilterSQL(_ queryengine.ResolveContext, op operator.OperatorType, value any) (string, []any, error) {
	if operator.IsCollectionOperator(op) {
		return queryengine.BuildCollectionFilterSQL("SELECT u.id::text AS value "+CurrentAssigneesScope, op, value)
	}
	if op == operator.OpIsEmpty || op == operator.OpIsNotEmpty {
		if value != nil {
			return "", nil, fmt.Errorf("empty handler checks do not accept value")
		}
		sql := "EXISTS (SELECT 1 " + CurrentAssigneesScope + ")"
		if op == operator.OpIsEmpty {
			sql = "NOT " + sql
		}
		return sql, nil, nil
	}
	negative := false
	switch op {
	case operator.OpNotEquals:
		op = operator.OpEquals
		negative = true
	case operator.OpNotContains:
		op = operator.OpContains
		negative = true
	case operator.OpAllNotIn:
		op = operator.OpIn
		negative = true
	}
	// User pickers submit IDs. Retain old saved name-based text filters.
	column := "u.username"
	isID := func(v any) bool { return uuid.Validate(fmt.Sprint(v)) == nil }
	if isID(value) {
		column = "u.id::text"
	} else {
		switch xs := value.(type) {
		case []string:
			if len(xs) > 0 && isID(xs[0]) {
				column = "u.id::text"
			}
		case []any:
			if len(xs) > 0 && isID(xs[0]) {
				column = "u.id::text"
			}
		}
	}
	build, ok := operator.GetOperator(op)
	if !ok {
		return "", nil, fmt.Errorf("unsupported handler operator %s", op)
	}
	predicate, args, err := build.Build(column, value)
	if err != nil {
		return "", nil, err
	}
	scope := CurrentAssigneesScope
	sql := "EXISTS (SELECT 1 " + scope + " AND (" + predicate + "))"
	if negative {
		sql = "NOT " + sql
	}
	return sql, args, nil
}
