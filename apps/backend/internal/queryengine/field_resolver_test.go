package queryengine

import (
	"strings"
	"testing"
)

func TestBusinessHierarchyResolver_SortUsesBaseNotParent(t *testing.T) {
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
	if !strings.Contains(resolved.Expression, "p_lead_business_parent.id") {
		t.Fatalf("filter/group Expression should prefer parent, got %s", resolved.Expression)
	}
	sortExpr := strings.TrimSpace(resolved.SortExpression)
	if sortExpr == "" {
		t.Fatal("SortExpression must be set")
	}
	if strings.Contains(sortExpr, "p_lead_business_parent") {
		t.Fatalf("SortExpression must not use parent coalesce, got %s", sortExpr)
	}
	if !strings.Contains(sortExpr, "p.lead_business_id") {
		t.Fatalf("SortExpression should use base column, got %s", sortExpr)
	}
}
