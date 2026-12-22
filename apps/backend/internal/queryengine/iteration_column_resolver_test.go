package queryengine

import (
	"strings"
	"testing"
)

func TestIterationColumnResolver_FilterUsesIterationID(t *testing.T) {
	resolved, err := (IterationColumnResolver{Expression: "r.iteration_id"}).Resolve(ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Expression != "r.iteration_id" {
		t.Fatalf("Expression=%q, want r.iteration_id", resolved.Expression)
	}
	if resolved.SortExpression == "" {
		t.Fatal("SortExpression empty")
	}
	if !strings.Contains(resolved.SortExpression, "THEN 0 ELSE 1") {
		t.Fatalf("ASC type rank should keep week=0: %s", resolved.SortExpression)
	}
}

func TestIterationColumnResolver_DescInvertsTypeRankSoWeekStaysFirst(t *testing.T) {
	resolved, err := (IterationColumnResolver{Expression: "r.iteration_id"}).Resolve(ResolveContext{
		ResourceAlias: "r",
		SortDirection: "DESC",
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !strings.Contains(resolved.SortExpression, "THEN 1 ELSE 0") {
		t.Fatalf("DESC type rank should invert week=1: %s", resolved.SortExpression)
	}
	if !strings.Contains(resolved.SortExpression, "i.year") || !strings.Contains(resolved.SortExpression, "i.sequence") {
		t.Fatalf("packed sort missing year/sequence: %s", resolved.SortExpression)
	}
}
