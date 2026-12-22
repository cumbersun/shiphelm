package queryengine

import (
	"strings"
	"testing"
)

func TestCommaSeparatedTextResolver_ResolveUsesLateralTokenJoin(t *testing.T) {
	resolved, err := (CommaSeparatedTextResolver{
		Column:     "client_type",
		TokenAlias: "csv_client_type",
	}).Resolve(ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Expression != "csv_client_type.token" {
		t.Fatalf("Expression=%q", resolved.Expression)
	}
	if resolved.SortExpression != "b.client_type" {
		t.Fatalf("SortExpression=%q", resolved.SortExpression)
	}
	if len(resolved.Joins) != 1 {
		t.Fatalf("Joins len=%d", len(resolved.Joins))
	}
	j := resolved.Joins[0]
	if j.Type != "LEFT" || j.Alias != "csv_client_type" || j.On != "TRUE" {
		t.Fatalf("unexpected join meta: %+v", j)
	}
	if !strings.Contains(j.Table, "LATERAL") || !strings.Contains(j.Table, "unnest") || !strings.Contains(j.Table, "b.client_type") {
		t.Fatalf("lateral table unexpected: %s", j.Table)
	}
}
