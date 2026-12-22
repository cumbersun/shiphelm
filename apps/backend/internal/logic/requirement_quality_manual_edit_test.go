package logic

import (
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/review"
)

func TestEditableManualQualityFindingAllowsInitialSaveAndAppliedRevision(t *testing.T) {
	unit := &review.QualityReviewUnit{
		Status: review.QualityPendingActions,
	}
	currentRound := &review.QualityReviewRound{AIResult: review.QualityAIResult{Findings: []review.QualityFinding{{
		ID:     "Q-01",
		Status: review.QualityFindingPending,
		WritePlan: review.QualityWritePlan{
			Mode: review.QualityWriteManual,
		},
	}}}}

	finding, revision, err := editableManualQualityFinding(unit, currentRound, "Q-01")
	if err != nil || finding == nil || revision {
		t.Fatalf("initial manual edit = finding:%v revision:%v err:%v", finding, revision, err)
	}

	currentRound.Resolutions = []review.QualityResolution{{FindingID: "Q-01", Action: review.QualityResolutionApplied}}
	finding, revision, err = editableManualQualityFinding(unit, currentRound, "Q-01")
	if err != nil || finding == nil || !revision {
		t.Fatalf("manual revision = finding:%v revision:%v err:%v", finding, revision, err)
	}
}

func TestEditableManualQualityFindingRejectsNotApplicableRevision(t *testing.T) {
	unit := &review.QualityReviewUnit{
		Status: review.QualityPendingActions,
	}
	currentRound := &review.QualityReviewRound{AIResult: review.QualityAIResult{Findings: []review.QualityFinding{{
		ID:     "Q-01",
		Status: review.QualityFindingPending,
		WritePlan: review.QualityWritePlan{
			Mode: review.QualityWriteManual,
		},
	}}}, Resolutions: []review.QualityResolution{{FindingID: "Q-01", Action: review.QualityResolutionNotApplicable}}}

	if _, _, err := editableManualQualityFinding(unit, currentRound, "Q-01"); err == nil {
		t.Fatal("not-applicable finding must not be editable")
	}
}

func TestNonNilQualityChangesNormalizesManualEditResolution(t *testing.T) {
	changes := nonNilQualityChanges(nil)
	if changes == nil {
		t.Fatal("manual edit resolution changes must serialize as an empty array")
	}
	if len(changes) != 0 {
		t.Fatalf("manual edit resolution changes length = %d, want 0", len(changes))
	}
}

func TestCarriedNotApplicableResolutionsPreservesOriginalAudit(t *testing.T) {
	createdAt := time.Date(2026, time.August, 21, 8, 0, 0, 0, time.UTC)
	resolutions := []review.QualityResolution{
		{ResolutionID: "applied-1", FindingID: "Q-01", Action: review.QualityResolutionApplied},
		{ResolutionID: "na-1", FindingID: "Q-02", Action: review.QualityResolutionNotApplicable, Reason: "不属于本周期范围", ActorID: "user-1", CreatedAt: createdAt},
	}

	carried := carriedNotApplicableResolutions(resolutions)
	if len(carried) != 1 {
		t.Fatalf("carried resolutions = %#v, want one not-applicable audit", carried)
	}
	if carried[0].ResolutionID != "na-1" || carried[0].Reason != "不属于本周期范围" || carried[0].ActorID != "user-1" || !carried[0].CreatedAt.Equal(createdAt) {
		t.Fatalf("carried not-applicable audit changed: %#v", carried[0])
	}
}
