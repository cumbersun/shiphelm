package productacceptance

import (
	"encoding/json"
	"testing"
	"time"
)

func TestQualificationHashPreservesLegacyFrozenFacts(t *testing.T) {
	f := CandidateFacts{FrozenFacts: FrozenFacts{RequirementID: "req", BusinessID: "business", SpaceID: "space", ExecutionPDID: "pd", SnapshotIDs: []string{"snapshot"}}, State: "eligible", Grade: 2, PDCompletedAt: time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC), SourceTaskIDs: []string{"task"}}
	// The pre-observation wire shape is the compatibility contract for runs
	// already frozen before this deployment, not a second business evaluator.
	legacy, err := fingerprint(struct {
		Business, Space, PD, State string
		Grade                      int
		Completed                  time.Time
		Snapshots, Tasks           []string
	}{f.BusinessID, f.SpaceID, f.ExecutionPDID, f.State, f.Grade, f.PDCompletedAt, f.SnapshotIDs, f.SourceTaskIDs})
	if err != nil {
		t.Fatal(err)
	}
	actual, err := qualificationContentHash(f)
	if err != nil || actual != legacy {
		t.Fatal("legacy frozen batch cannot replay", actual, legacy, err)
	}
	f.CompletionObservation = json.RawMessage(`[["task","PD验收","completed","2026-11-06T08:00:00.000000"]]`)
	actual, err = qualificationContentHash(f)
	// Observation is scan-recovery metadata, not a change to sampling eligibility.
	// Keeping it out of this hash also lets an older worker parse new batch facts
	// without breaking the original qualification-hash protocol.
	if err != nil || actual != legacy {
		t.Fatal("scan metadata changed the frozen qualification protocol", err)
	}
}
