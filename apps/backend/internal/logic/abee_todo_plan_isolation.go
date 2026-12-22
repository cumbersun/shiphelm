package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Only a machine-scoped planning failure may quarantine a family. Other
// independently checked receipts remain valid: no model is asked to repeat an
// already completed audit or to turn a genuine blocker into an acceptance.
func isolateAbeeTodoPlanFailure(e AbeeTodoEvidence, r AbeeTodoReview, failure *abeeTodoSourceContractError) AbeeTodoReview {
	pending := map[string]string{}
	for id, code := range r.PendingSources {
		pending[id] = code
	}
	pending[failure.SourceHandle] = failure.Code
	blocked := map[string]bool{failure.SourceHandle: true}
	x := AbeeTodoExtraction{Candidates: r.Accepted, TaskUpdates: r.ApprovedTaskUpdates}
	for _, family := range abeeTodoReviewPacks(e, x, 1) {
		bad := false
		for _, id := range family {
			bad = bad || id == failure.SourceHandle
		}
		if bad {
			for _, id := range family {
				pending[id] = failure.Code
				blocked[id] = true
			}
		}
	}
	kept := make([]AbeeTodoExtractCandidate, 0, len(r.Accepted))
	for _, c := range r.Accepted {
		if !blocked[c.SourceHandle] {
			kept = append(kept, c)
		}
	}
	updates := make([]AbeeTodoTaskUpdate, 0, len(r.ApprovedTaskUpdates))
	for _, u := range r.ApprovedTaskUpdates {
		if !blocked[u.SourceHandle] {
			updates = append(updates, u)
		}
	}
	r.Accepted = kept
	r.ApprovedTaskUpdates = updates
	r.PendingSources = pending
	r.Ready = len(kept) > 0 || len(updates) > 0
	raw, _ := json.Marshal(struct {
		Reviewed string
		Pending  map[string]string
	}{r.ResultDigest, pending})
	h := sha256.Sum256(raw)
	r.ResultDigest = hex.EncodeToString(h[:])
	return r
}
