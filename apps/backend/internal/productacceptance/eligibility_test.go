package productacceptance

import (
	"testing"
	"time"
)

func TestEligibilityRequiresAllPDTasksAndUniquePrimary(t *testing.T) {
	completed := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)
	base := EligibilityInput{RequirementType: "PRODUCT", Grade: 2, BusinessID: "business", PrimaryPDs: []string{"pd"}, PrimaryPDValid: true, Tasks: []PDTaskEvidence{{ID: "a", CompletedAt: &completed, SnapshotID: "snapshot-a"}, {ID: "b", CompletedAt: &completed, SnapshotID: "snapshot-b"}}}
	got := EvaluateEligibility(base)
	if got.State != "eligible" || got.PD != "pd" || !got.CompletedAt.Equal(completed) || len(got.SnapshotIDs) != 2 {
		t.Fatalf("eligible %+v", got)
	}
	base.Tasks[1].CompletedAt = nil
	got = EvaluateEligibility(base)
	if got.State != "paused" {
		t.Fatalf("partial set %+v", got)
	}
	base.Tasks = nil
	if got := EvaluateEligibility(base); got.State != "paused" {
		t.Fatalf("empty set eligible %+v", got)
	}
	base.Tasks = []PDTaskEvidence{{ID: "a", CompletedAt: &completed, SnapshotID: "snapshot-a"}}
	base.PrimaryPDs = nil
	if got := EvaluateEligibility(base); got.State != "quarantined" || got.Reason != "primary_pd_missing" {
		t.Fatal(got)
	}
	base.PrimaryPDs = []string{"a", "b"}
	if got := EvaluateEligibility(base); got.Reason != "primary_pd_ambiguous" {
		t.Fatal(got)
	}
	base.PrimaryPDs = []string{"pd"}
	base.Tasks[0].SnapshotID = ""
	if got := EvaluateEligibility(base); got.Reason != "report_evidence_missing" {
		t.Fatal(got)
	}
	base.Grade = 1
	if got := EvaluateEligibility(base); got.State != "excluded" {
		t.Fatal(got)
	}
}
func TestEligibilitySnapshotOrderAndCompletionTime(t *testing.T) {
	earlier := time.Now().UTC()
	later := earlier.Add(time.Hour)
	in := EligibilityInput{RequirementType: "PRODUCT", Grade: 4, BusinessID: "business", PrimaryPDs: []string{"pd", "pd"}, PrimaryPDValid: true, Tasks: []PDTaskEvidence{{ID: "b", CompletedAt: &earlier, SnapshotID: "b"}, {ID: "a", CompletedAt: &later, SnapshotID: "a"}}}
	got := EvaluateEligibility(in)
	if got.State != "eligible" || !got.CompletedAt.Equal(later) || got.SnapshotIDs[0] != "a" {
		t.Fatal(got)
	}
	in.PrimaryPDValid = false
	if got := EvaluateEligibility(in); got.Reason != "primary_pd_invalid" {
		t.Fatal(got)
	}
	in.PrimaryPDValid = true
	in.BusinessID = ""
	if got := EvaluateEligibility(in); got.Reason != "business_missing" {
		t.Fatal(got)
	}
	in.BusinessID = "business"
	in.Grade = 0
	if got := EvaluateEligibility(in); got.Reason != "grade_invalid" {
		t.Fatal(got)
	}
}
