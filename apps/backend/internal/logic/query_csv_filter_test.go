package logic

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestBuildCommaSeparatedTextCondition_TokenSemantics(t *testing.T) {
	resolver := queryengine.CommaSeparatedTextResolver{Column: "client_type"}
	ctx := queryengine.ResolveContext{ResourceAlias: "b"}

	eq, args, err := buildCommaSeparatedTextCondition(resolver, operator.OpEquals, "be", ctx)
	if err != nil {
		t.Fatalf("equals: %v", err)
	}
	if len(args) != 1 || args[0] != "be" {
		t.Fatalf("equals args=%v", args)
	}
	if !strings.Contains(eq, "EXISTS") || !strings.Contains(eq, "b.client_type") || !strings.Contains(eq, "btrim(u.x) = ?") {
		t.Fatalf("equals sql unexpected: %s", eq)
	}
	if strings.Contains(eq, "JOIN") {
		t.Fatalf("filter must not use JOIN: %s", eq)
	}

	neq, _, err := buildCommaSeparatedTextCondition(resolver, operator.OpNotEquals, "be", ctx)
	if err != nil {
		t.Fatalf("not_equals: %v", err)
	}
	if !strings.Contains(neq, "NOT EXISTS") {
		t.Fatalf("not_equals sql unexpected: %s", neq)
	}

	inSQL, inArgs, err := buildCommaSeparatedTextCondition(resolver, operator.OpIn, []any{"be", "android"}, ctx)
	if err != nil {
		t.Fatalf("in: %v", err)
	}
	if len(inArgs) != 2 || !strings.Contains(inSQL, "IN (?, ?)") {
		t.Fatalf("in sql=%s args=%v", inSQL, inArgs)
	}

	emptySQL, emptyArgs, err := buildCommaSeparatedTextCondition(resolver, operator.OpIsEmpty, nil, ctx)
	if err != nil {
		t.Fatalf("is_empty: %v", err)
	}
	if len(emptyArgs) != 0 || !strings.Contains(emptySQL, "NOT EXISTS") || !strings.Contains(emptySQL, "btrim(u.x) <> ''") {
		t.Fatalf("is_empty sql=%s args=%v", emptySQL, emptyArgs)
	}
}
