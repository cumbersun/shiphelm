package queryengine

import (
	"strings"
	"testing"
)

func TestBusinessHierarchyResolver_ResolvesLeafNameAndJoins(t *testing.T) {
	r := BusinessHierarchyResolver{
		BaseResolver: DirectColumnResolver{Expression: "p.lead_business_id"},
		LeafAlias:    "p_lead_business_leaf",
		ParentAlias:  "p_lead_business_parent",
	}
	resolved, err := r.Resolve(ResolveContext{ResourceAlias: "p"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved == nil {
		t.Fatal("resolved is nil")
	}
	wantExpr := "COALESCE(NULLIF(p_lead_business_leaf.name, ''), '')"
	if !strings.Contains(resolved.Expression, wantExpr) {
		t.Fatalf("Expression should use leaf business name, want %q in %q", wantExpr, resolved.Expression)
	}
	if strings.Contains(resolved.Expression, "p_lead_business_parent") {
		t.Fatalf("Expression must not reference parent alias, got %q", resolved.Expression)
	}
	if strings.Contains(resolved.Expression, ".id") {
		t.Fatalf("Expression must not reference .id column, got %q", resolved.Expression)
	}
	if resolved.SortExpression != "" {
		t.Fatalf("SortExpression should be empty, got %q", resolved.SortExpression)
	}
	if len(resolved.Joins) != 2 {
		t.Fatalf("expected 2 business hierarchy joins, got %d: %+v", len(resolved.Joins), resolved.Joins)
	}
	leafJoin, parentJoin := resolved.Joins[0], resolved.Joins[1]
	if leafJoin.Type != "LEFT" || leafJoin.Table != "business" || leafJoin.Alias != "p_lead_business_leaf" ||
		!strings.Contains(leafJoin.On, "p_lead_business_leaf.id::text = (p.lead_business_id)::text") {
		t.Fatalf("unexpected leaf join: %+v", leafJoin)
	}
	if parentJoin.Type != "LEFT" || parentJoin.Table != "business" || parentJoin.Alias != "p_lead_business_parent" ||
		!strings.Contains(parentJoin.On, "p_lead_business_parent.id = p_lead_business_leaf.parent_id") {
		t.Fatalf("unexpected parent join: %+v", parentJoin)
	}
}
