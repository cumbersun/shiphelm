package productacceptance

import (
	"strings"
	"testing"
	"time"
)

func TestOwnerAssignmentOrderingAndSelfExclusion(t *testing.T) {
	earlier := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Hour)
	owners := []Reviewer{{ID: "self", Unfinished: 0}, {ID: "busy", Unfinished: 3}, {ID: "b", Unfinished: 1, LastAssigned: &earlier}, {ID: "a", Unfinished: 1, LastAssigned: &earlier}, {ID: "recent", Unfinished: 1, LastAssigned: &later}}
	got, err := AssignOwner("self", owners)
	if err != nil {
		t.Fatal(err)
	}
	if got.ReviewerID != "a" || got.PendingPMO {
		t.Fatalf("bad assignment %+v", got)
	}
	owners = append(owners, Reviewer{ID: "never", Unfinished: 1})
	got, err = AssignOwner("self", owners)
	if err != nil || got.ReviewerID != "never" {
		t.Fatalf("never-assigned must win: %+v %v", got, err)
	}
	// Caller holds a transaction lock and immediately reserves selected workload.
	for i := range owners {
		if owners[i].ID == "never" {
			owners[i].Unfinished++
		}
	}
	got, _ = AssignOwner("self", owners)
	if got.ReviewerID != "a" {
		t.Fatalf("same-batch reservation ignored %+v", got)
	}
}
func TestAssignmentPMOFallbackAndErrors(t *testing.T) {
	for _, owners := range [][]Reviewer{nil, {{ID: "pd"}}} {
		got, err := AssignOwner("pd", owners)
		if err == nil || !strings.Contains(err.Error(), "no_non_self_owner") || got.ReviewerID != "" || got.PendingPMO {
			t.Fatalf("missing Owner must fail without PMO fallback: %+v %v", got, err)
		}
	}
	got, err := AssignLeader("pd", "pd", "pmo")
	if err != nil || !got.PendingPMO {
		t.Fatalf("self leader must go to PMO %+v %v", got, err)
	}
	got, err = AssignLeader("pd", "", "pmo")
	if err != nil || !got.Skipped || got.ReviewerID != "" || got.PendingPMO || got.Reason != "leader_mapping_missing" {
		t.Fatalf("unconfigured leader must be skipped: %+v %v", got, err)
	}
	if got, err := AssignLeader("pd", "", ""); err != nil || got.ReviewerID != "" || got.Reason != "leader_mapping_missing" {
		t.Fatal("unconfigured leader must not require PMO")
	}
	if _, err := AssignLeader("", "", "pmo"); err == nil {
		t.Fatal("missing execution PD must fail")
	}
}
