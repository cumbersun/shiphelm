package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestBuildLifecycleResponseCardsAddsReadableFields(t *testing.T) {
	t.Parallel()

	cards := map[string]types.LifecycleCardState{
		"P1": {Status: types.LifecycleCardStatusDone},
		"V3": {Status: types.LifecycleCardStatusActive},
	}

	got := buildLifecycleResponseCards(cards)

	if got["P1"].StatusText != "已完成" {
		t.Fatalf("P1 statusText = %q, want 已完成", got["P1"].StatusText)
	}
	if got["P1"].Title != "需求调研" {
		t.Fatalf("P1 title = %q, want 需求调研", got["P1"].Title)
	}
	if got["P1"].PhaseName == "" {
		t.Fatal("P1 phaseName should not be empty")
	}
	if got["V3"].StatusText != "进行中" {
		t.Fatalf("V3 statusText = %q, want 进行中", got["V3"].StatusText)
	}
}
