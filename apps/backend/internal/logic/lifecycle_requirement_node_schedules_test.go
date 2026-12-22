package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/model"
)

func TestSortRequirementNodesByPhaseAndSortOrder(t *testing.T) {
	phaseOrderByID := map[string]int64{
		"phase-2": 2,
		"phase-1": 1,
	}
	nodes := []*model.RequirementNodes{
		{Id: "n3", RequirementPhaseId: "phase-2", SortOrder: 1},
		{Id: "n2", RequirementPhaseId: "phase-1", SortOrder: 2},
		{Id: "n1", RequirementPhaseId: "phase-1", SortOrder: 1},
		{Id: "n4", RequirementPhaseId: "phase-2", SortOrder: 2},
	}

	sortRequirementNodesByPhaseAndSortOrder(nodes, phaseOrderByID)

	want := []string{"n1", "n2", "n3", "n4"}
	for i, id := range want {
		if nodes[i] == nil || nodes[i].Id != id {
			t.Fatalf("index %d: got %v, want %s", i, nodes[i], id)
		}
	}
}

func TestSortRequirementNodesByPhaseAndSortOrder_MissingPhaseGoesLast(t *testing.T) {
	phaseOrderByID := map[string]int64{
		"phase-1": 1,
	}
	nodes := []*model.RequirementNodes{
		{Id: "n2", RequirementPhaseId: "missing", SortOrder: 1},
		{Id: "n1", RequirementPhaseId: "phase-1", SortOrder: 2},
	}

	sortRequirementNodesByPhaseAndSortOrder(nodes, phaseOrderByID)

	if nodes[0].Id != "n1" || nodes[1].Id != "n2" {
		t.Fatalf("got [%s, %s], want [n1, n2]", nodes[0].Id, nodes[1].Id)
	}
}
