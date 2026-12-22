package workbench

import (
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestToItemDoesNotExposeInheritedRequirementBusinessID(t *testing.T) {
	row := repo.WorkbenchWorkItemRow{
		Id:            "work-item-1",
		WorkItemType:  "requirement",
		RequirementId: "requirement-1",
		BusinessId:    stringPtr("parent-business-1"),
	}

	item := toItem(row, nil)
	if item.Requirement.BusinessId != "" {
		t.Fatalf("requirement businessId = %q, want empty for child WorkItem", item.Requirement.BusinessId)
	}
}

func stringPtr(value string) *string {
	return &value
}
