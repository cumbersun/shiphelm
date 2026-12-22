package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestBugProjectIDDoesNotFallbackToRequirement(t *testing.T) {
	withoutProject := bugProjectIDFromRequest(&types.CreateBugReq{RequirementId: "requirement-1"})
	if withoutProject.Valid {
		t.Fatalf("project id unexpectedly inherited from requirement: %#v", withoutProject)
	}

	withProject := bugProjectIDFromRequest(&types.CreateBugReq{ProjectId: "project-1", RequirementId: "requirement-1"})
	if !withProject.Valid || withProject.String != "project-1" {
		t.Fatalf("explicit project id = %#v, want project-1", withProject)
	}
}
