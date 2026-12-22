package logic

import (
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"testing"
)

func TestWorkflowRequirementPatchOnlySelectedFields(t *testing.T) {
	patch, followers, err := workflowRequirementPatch(we.Values{"info_review_complexity": "L2", "actual_proposer": "需求人", "follower_user_ids": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if patch.InfoReviewComplexity == nil || *patch.InfoReviewComplexity != "L2" || !patch.ActualProposer.Set || followers == nil {
		t.Fatalf("missing mapping: %+v %v", patch, followers)
	}
	if patch.ProjectID != nil || patch.LeadBusinessID != nil || patch.Members != nil || patch.IterationID != nil {
		t.Fatalf("unselected fields written: %+v", patch)
	}
	if _, _, err := workflowRequirementPatch(we.Values{"status": "DONE"}); err == nil {
		t.Fatal("unknown write accepted")
	}
}
