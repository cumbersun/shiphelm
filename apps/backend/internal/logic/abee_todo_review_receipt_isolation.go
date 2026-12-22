package logic

import (
	"encoding/json"
	"errors"
	"fmt"
)

// A typed, source-scoped invalid verdict does not revoke other independent
// verdicts in the same model response. Revalidate those unchanged receipts with
// the complete original window as read-only context. Malformed envelopes and
// unscoped failures never use this path, and linked source families stay held.
func isolateAbeeTodoReviewReceipt(e AbeeTodoEvidence, x AbeeTodoExtraction, raw []byte, cause error) (AbeeTodoReview, error) {
	var scoped *abeeTodoSourceContractError
	if !e.isolationEnabled || !errors.As(cause, &scoped) || e.parts[scoped.SourceHandle] == nil {
		return AbeeTodoReview{}, cause
	}
	var original AbeeTodoReview
	if err := json.Unmarshal([]byte(abeeAgentJSONPayload(string(raw))), &original); err != nil {
		return AbeeTodoReview{}, err
	}
	blocked := map[string]string{}
	families := abeeTodoReviewPacks(e, x, 1)
	for remaining := len(e.Sources); remaining > 0; remaining-- {
		before := len(blocked)
		for _, family := range families {
			for _, id := range family {
				if id == scoped.SourceHandle {
					for _, member := range family {
						blocked[member] = scoped.Code
					}
					break
				}
			}
		}
		if len(blocked) <= before {
			return AbeeTodoReview{}, fmt.Errorf("review quarantine made no bounded progress")
		}
		ids := []string{}
		for _, s := range e.Sources {
			if blocked[s.Handle] == "" {
				ids = append(ids, s.Handle)
			}
		}
		if len(ids) == 0 {
			return AbeeTodoReview{PendingSources: blocked}, nil
		}
		pe, px, _, err := abeeTodoReviewPack(e, x, ids, []byte("{}"))
		if err != nil {
			return AbeeTodoReview{}, err
		}
		wanted := map[string]bool{}
		for _, id := range ids {
			wanted[id] = true
		}
		candidates := map[string]bool{}
		for _, c := range px.Candidates {
			candidates[c.CandidateHandle] = true
		}
		updates := map[string]bool{}
		for _, u := range px.TaskUpdates {
			updates[u.UpdateHandle] = true
		}
		filtered := original
		filtered.Coverage = []AbeeTodoCoverage{}
		filtered.Verdicts = []AbeeTodoReviewVerdict{}
		filtered.TaskUpdateVerdicts = nil
		for _, v := range original.Coverage {
			if wanted[v.SourceHandle] {
				filtered.Coverage = append(filtered.Coverage, v)
			}
		}
		for _, v := range original.Verdicts {
			if candidates[v.CandidateHandle] {
				filtered.Verdicts = append(filtered.Verdicts, v)
			}
		}
		for _, v := range original.TaskUpdateVerdicts {
			if updates[v.UpdateHandle] {
				filtered.TaskUpdateVerdicts = append(filtered.TaskUpdateVerdicts, v)
			}
		}
		b, err := json.Marshal(filtered)
		if err != nil {
			return AbeeTodoReview{}, err
		}
		r, err := ValidateAbeeTodoReview(pe, px, b)
		if err == nil {
			if r.PendingSources == nil {
				r.PendingSources = map[string]string{}
			}
			for id, code := range blocked {
				r.PendingSources[id] = code
			}
			r.Ready = len(r.Accepted) > 0 || len(r.ApprovedTaskUpdates) > 0
			return r, nil
		}
		if !errors.As(err, &scoped) || pe.parts[scoped.SourceHandle] == nil {
			return AbeeTodoReview{}, err
		}
	}
	return AbeeTodoReview{}, fmt.Errorf("review quarantine exceeded source bound")
}
