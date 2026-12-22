package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	queryrelated "gateai_aicp/apps/backend/internal/queryengine/sources/related"
)

func (l *SearchQueryLogic) buildRelatedFilterSQL(node *QueryFilterNode, parent *queryBuildState) (string, []any, error) {
	var definition *queryrelated.Definition
	for _, candidate := range queryrelated.Definitions(parent.resource.Entity) {
		if candidate.Field.Key == node.Field {
			copy := candidate
			definition = &copy
			break
		}
	}
	if definition == nil {
		return "", nil, fmt.Errorf("unsupported related field %s", node.Field)
	}
	op := strings.TrimSpace(node.Operator)
	presence := op == "is_empty" || op == "is_not_empty"
	if !presence && op != "any" && op != "none" && op != "all" {
		return "", nil, fmt.Errorf("unsupported related operator %s", op)
	}
	if len(node.Children) > 0 || node.Logic != "" {
		return "", nil, fmt.Errorf("related predicates belong in value")
	}
	target := definition.Target
	scopeState := newQueryBuildState(target)
	scopeReq := &QuerySearchRequest{Entity: target.Entity}
	if parent.request != nil {
		scopeReq.SpaceID = parent.request.SpaceID
		scopeReq.SpaceIDs = parent.request.SpaceIDs
	}
	scopeSQL, scopeArgs, err := l.buildDefaultFilterSQL(scopeReq, target, scopeState)
	if err != nil {
		return "", nil, err
	}
	scopeState.addJoins(definition.Joins)
	// Task/node children inherit the readable owner scope, not the legacy work_item
	// resource (whose fields and space filter project from BUG/requirement).
	if definition.OwnerScope != nil {
		owner := *definition.OwnerScope
		ownerSQL, ownerArgs, scopeErr := l.buildDefaultFilterSQL(scopeReq, owner, scopeState)
		if scopeErr != nil {
			return "", nil, scopeErr
		}
		if ownerSQL != "" {
			scopeSQL = "(" + scopeSQL + ") AND (" + ownerSQL + ")"
		}
		scopeArgs = append(scopeArgs, ownerArgs...)
	}
	selectSQL := func(state *queryBuildState, predicate string) string {
		from := target.Table + " " + target.Alias
		for _, join := range state.joinList() {
			from += " " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On
		}
		where := definition.OwnerExpression + " IS NOT NULL"
		if scopeSQL != "" {
			where += " AND (" + scopeSQL + ")"
		}
		if predicate != "" {
			where += " AND (" + predicate + ")"
		}
		return "SELECT " + definition.OwnerExpression + "::text AS owner_id FROM " + from + " WHERE " + where
	}
	exists := func(query string) string {
		// Parent correlation is outside the child SELECT. Child joins may safely use
		// their original aliases, including a project alias matching the outer owner.
		return "EXISTS (SELECT 1 FROM (" + query + ") related_match WHERE related_match.owner_id = " + parent.resource.Alias + ".id::text)"
	}
	scopeExists := exists(selectSQL(scopeState, ""))
	if presence {
		if node.Value != nil {
			return "", nil, fmt.Errorf("related empty checks do not accept value")
		}
		if op == "is_empty" {
			scopeExists = "NOT " + scopeExists
		}
		return scopeExists, scopeArgs, nil
	}
	raw, err := json.Marshal(node.Value)
	if err != nil {
		return "", nil, err
	}
	var predicate QueryFilterNode
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&predicate); err != nil {
		return "", nil, fmt.Errorf("invalid related predicate: %w", err)
	}
	if err = validateRelatedPredicate(&predicate); err != nil {
		return "", nil, err
	}
	child := newQueryBuildState(target)
	if err = l.validateRequestKeys(&QuerySearchRequest{Filter: predicate}, child); err != nil {
		return "", nil, err
	}
	predicateSQL, predicateArgs, err := l.buildFilterSQL(&predicate, child)
	if err != nil {
		return "", nil, err
	}
	if predicateSQL == "" {
		return "", nil, fmt.Errorf("related predicate must not be empty")
	}
	child.addJoins(scopeState.joins)
	args := append(append([]any{}, scopeArgs...), predicateArgs...)
	switch op {
	case "any":
		return exists(selectSQL(child, predicateSQL)), args, nil
	case "none":
		return "NOT " + exists(selectSQL(child, predicateSQL)), args, nil
	default:
		counter := exists(selectSQL(child, "("+predicateSQL+") IS NOT TRUE"))
		return "(" + scopeExists + " AND NOT " + counter + ")", append(append([]any{}, scopeArgs...), args...), nil
	}
}

func validateRelatedPredicate(node *QueryFilterNode) error {
	if len(node.Children) > 0 {
		if node.Field != "" || node.Operator != "" || node.Value != nil {
			return fmt.Errorf("mixed related group and condition")
		}
		if !strings.EqualFold(node.Logic, "and") && !strings.EqualFold(node.Logic, "or") {
			return fmt.Errorf("invalid related group logic")
		}
		for i := range node.Children {
			if err := validateRelatedPredicate(&node.Children[i]); err != nil {
				return err
			}
		}
		return nil
	}
	if strings.TrimSpace(node.Field) == "" || strings.TrimSpace(node.Operator) == "" || node.Logic != "" {
		return fmt.Errorf("related predicate has an incomplete condition or empty group")
	}
	if node.Operator != "is_empty" && node.Operator != "is_not_empty" && (node.Value == nil || node.Value == "") {
		return fmt.Errorf("related condition value is required")
	}
	return nil
}
