package operator_test

import (
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestWrapNullInclusiveInequality(t *testing.T) {
	expr := "b.requirement_id"

	got := operator.WrapNullInclusiveInequality(expr, operator.OpNotEquals, "b.requirement_id <> ?")
	want := "(b.requirement_id IS NULL OR b.requirement_id <> ?)"
	if got != want {
		t.Fatalf("not_equals: got %q want %q", got, want)
	}

	got = operator.WrapNullInclusiveInequality(expr, operator.OpAllNotIn, "b.requirement_id NOT IN (?, ?)")
	want = "(b.requirement_id IS NULL OR b.requirement_id NOT IN (?, ?))"
	if got != want {
		t.Fatalf("all_not_in: got %q want %q", got, want)
	}

	got = operator.WrapNullInclusiveInequality(expr, operator.OpEquals, "b.requirement_id = ?")
	if got != "b.requirement_id = ?" {
		t.Fatalf("equals should stay unchanged, got %q", got)
	}
}
