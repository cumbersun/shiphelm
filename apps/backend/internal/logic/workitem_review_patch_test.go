package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestReviewWorkItemPatchAllowsDescription(t *testing.T) {
	description := "补充审查任务说明"
	if reviewWorkItemHasRestrictedPatch(&types.PatchWorkItemRequest{Description: &description}) {
		t.Fatal("review work item description should be editable")
	}
}

func TestReviewWorkItemPatchKeepsSystemFieldsRestricted(t *testing.T) {
	title := "不允许修改的系统标题"
	if !reviewWorkItemHasRestrictedPatch(&types.PatchWorkItemRequest{Title: &title}) {
		t.Fatal("review work item title should remain system-managed")
	}
}

func TestReviewWorkItemPatchKeepsReleaseTagRestricted(t *testing.T) {
	if !reviewWorkItemHasRestrictedPatch(&types.PatchWorkItemRequest{
		ReleaseTag: types.NullableString{Set: true, Value: "FE"},
	}) {
		t.Fatal("review work item release_tag should remain system-managed")
	}
}

func TestReviewWorkItemPatchRestrictsEstimateDaysOnlyWhenProvided(t *testing.T) {
	if reviewWorkItemHasRestrictedPatch(&types.PatchWorkItemRequest{}) {
		t.Fatal("omitted estimate_days must not be treated as a restricted patch")
	}
	for _, patch := range []types.NullableFloat64{
		{Set: true, Value: 1},
		{Set: true, Null: true},
	} {
		if !reviewWorkItemHasRestrictedPatch(&types.PatchWorkItemRequest{EstimateDays: patch}) {
			t.Fatalf("provided estimate_days %+v should remain restricted for review work items", patch)
		}
	}
}
