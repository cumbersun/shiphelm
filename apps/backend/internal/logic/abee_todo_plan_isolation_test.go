package logic

import (
	"strings"
	"testing"
)

func TestTodoPlanQuarantinePreservesAcceptedSiblingOfBusinessHold(t *testing.T) {
	e, _ := todoBatchFixture(t)
	r := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), PendingSources: map[string]string{"om_08": "AWAITING_CLARIFICATION"}, Accepted: []AbeeTodoExtractCandidate{{SourceHandle: "om_00", CandidateHandle: "blocked"}, {SourceHandle: "om_01", CandidateHandle: "reply"}, {SourceHandle: "om_08", CandidateHandle: "accepted-sibling"}}}
	r = isolateAbeeTodoPlanFailure(e, r, &abeeTodoSourceContractError{SourceHandle: "om_00", Code: "PLAN_SOURCE_CONTRACT_INVALID"})
	if !r.Ready || len(r.Accepted) != 1 || r.Accepted[0].CandidateHandle != "accepted-sibling" || r.PendingSources["om_01"] == "" || r.PendingSources["om_08"] != "AWAITING_CLARIFICATION" || r.ResultDigest == strings.Repeat("a", 64) {
		t.Fatalf("plan quarantine widened to unrelated accepted sibling: %+v", r)
	}
}
