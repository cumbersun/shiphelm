package requirement

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
)

func TestRequirementUserRoleKeyResolver_SortExpressionIsScalarSubquery(t *testing.T) {
	resolved, err := (RequirementUserRoleKeyResolver{
		Alias:     "rp_pd",
		RoleAlias: "role_pd",
		RoleKeys:  []string{"PD"},
	}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Expression != "rp_pd.user_id" {
		t.Fatalf("Expression=%q, want rp_pd.user_id", resolved.Expression)
	}
	if len(resolved.Joins) == 0 {
		t.Fatal("filter path still needs Joins")
	}
	sortExpr := strings.TrimSpace(resolved.SortExpression)
	if sortExpr == "" {
		t.Fatal("SortExpression must be set for role-user sort")
	}
	if !strings.Contains(sortExpr, "SELECT MIN(rp_sort.user_id::text)") {
		t.Fatalf("SortExpression missing MIN subquery: %s", sortExpr)
	}
	if !strings.Contains(sortExpr, "rp_sort.requirement_id = r.id") {
		t.Fatalf("SortExpression must correlate to resource id: %s", sortExpr)
	}
	if !strings.Contains(sortExpr, "'PD'") {
		t.Fatalf("SortExpression must filter role_key PD: %s", sortExpr)
	}
}

func TestCurrentVisibleNodeResolver_MapsTerminalStatusAwayFromTemplateText(t *testing.T) {
	resolved, err := (CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	expr := strings.TrimSpace(resolved.Expression)
	if !strings.Contains(expr, "WHEN r.status = 'DONE' THEN 'completed'") {
		t.Fatalf("Expression missing DONE→completed mapping: %s", expr)
	}
	if !strings.Contains(expr, "WHEN r.status = 'TERMINATED' THEN 'terminated'") {
		t.Fatalf("Expression missing TERMINATED→terminated mapping: %s", expr)
	}
	if !strings.Contains(expr, "ELSE rtn_visible.status_text") {
		t.Fatalf("Expression missing template status_text fallback: %s", expr)
	}
	if expr == "rtn_visible.status_text" {
		t.Fatal("Expression must not be raw status_text; terminal requirements would inflate in-progress groups")
	}
	if len(resolved.Joins) != 4 {
		t.Fatalf("Joins len=%d, want 4", len(resolved.Joins))
	}
}

