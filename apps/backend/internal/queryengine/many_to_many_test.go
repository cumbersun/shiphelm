package queryengine

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestManyToManyIDResolver_ResolveJoins(t *testing.T) {
	resolved, err := (ManyToManyIDResolver{
		BindingTable: "requirement_tags",
		BindingAlias: "rt_tags",
		OwnerColumn:  "requirement_id",
		ValueColumn:  "tag_id",
		TargetTable:  "tags",
		TargetAlias:  "tag_tags",
	}).Resolve(ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Expression != "tag_tags.id" {
		t.Fatalf("Expression=%q", resolved.Expression)
	}
	if len(resolved.Joins) != 2 {
		t.Fatalf("Joins len=%d", len(resolved.Joins))
	}
	if resolved.Joins[0].Type != "LEFT" || resolved.Joins[0].Table != "requirement_tags" {
		t.Fatalf("bind join=%+v", resolved.Joins[0])
	}
	if !strings.Contains(resolved.Joins[0].On, "r.id = rt_tags.requirement_id") {
		t.Fatalf("bind on=%s", resolved.Joins[0].On)
	}
}

func TestManyToManyIDResolver_BuildFilterSQL(t *testing.T) {
	resolver := ManyToManyIDResolver{
		BindingTable: "requirement_tags",
		OwnerColumn:  "requirement_id",
		ValueColumn:  "tag_id",
		TargetTable:  "tags",
	}
	ctx := ResolveContext{ResourceAlias: "r"}

	inSQL, args, err := resolver.BuildFilterSQL(ctx, operator.OpIn, []any{"t1", "t2"})
	if err != nil {
		t.Fatalf("in: %v", err)
	}
	if len(args) != 2 || !strings.Contains(inSQL, "EXISTS") || !strings.Contains(inSQL, "t_f.id IN") {
		t.Fatalf("in sql=%s args=%v", inSQL, args)
	}

	notIn, _, err := resolver.BuildFilterSQL(ctx, operator.OpAllNotIn, []any{"t1"})
	if err != nil {
		t.Fatalf("all_not_in: %v", err)
	}
	if !strings.Contains(notIn, "NOT EXISTS") {
		t.Fatalf("all_not_in sql=%s", notIn)
	}

	emptySQL, emptyArgs, err := resolver.BuildFilterSQL(ctx, operator.OpIsEmpty, nil)
	if err != nil {
		t.Fatalf("is_empty: %v", err)
	}
	if len(emptyArgs) != 0 || !strings.HasPrefix(emptySQL, "NOT EXISTS") {
		t.Fatalf("is_empty sql=%s args=%v", emptySQL, emptyArgs)
	}

	eqSQL, eqArgs, err := resolver.BuildFilterSQL(ctx, operator.OpEquals, "05f7fb2b-a034-4a27-8150-e16601cea50b")
	if err != nil {
		t.Fatalf("equals: %v", err)
	}
	if len(eqArgs) != 1 || eqArgs[0] != "05f7fb2b-a034-4a27-8150-e16601cea50b" {
		t.Fatalf("equals args=%v", eqArgs)
	}
	if !strings.Contains(eqSQL, "EXISTS") || !strings.Contains(eqSQL, "t_f.id IN") {
		t.Fatalf("equals sql=%s", eqSQL)
	}

	if _, _, err := resolver.BuildFilterSQL(ctx, operator.OpContains, "x"); err == nil {
		t.Fatal("unsupported operator should fail")
	}
}
