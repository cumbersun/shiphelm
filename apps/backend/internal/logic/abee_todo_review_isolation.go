package logic

import (
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"sort"
)

func abeeTodoReadableDeferredContext(s AbeeTodoEvidenceSource, code string) bool {
	if s.UpperMessageID != "" || s.RootID != "" || s.ParentID != "" || s.ThreadID != "" || s.SenderType == "app" {
		return false
	}
	switch code {
	case "REVIEW_NEEDS_RECHECK", "EXTRACT_NEEDS_RECHECK", "CANDIDATE_NEEDS_RECHECK", "EXTRACT_SOURCE_CONTRACT_INVALID", "REVIEW_SOURCE_CONTRACT_INVALID", "PLAN_SOURCE_CONTRACT_INVALID", "EXTRACT_CONTRACT_INVALID", "REVIEW_CONTRACT_INVALID":
		return true
	}
	return false
}

// Locate explicit evidence gaps using structured fields, never reason text.
// A clean source deferred only by the whole-window contract is re-examined in
// a smaller frozen pack; its former verdict is not promoted to an acceptance.
func abeeTodoReviewPendingSources(e AbeeTodoEvidence, extraction AbeeTodoExtraction, review AbeeTodoReview) map[string]string {
	pending := map[string]string{}
	for _, row := range extraction.Coverage {
		if row.Status == "defer" {
			pending[row.SourceHandle] = "EXTRACT_NEEDS_RECHECK"
		}
	}
	for _, row := range review.Coverage {
		if row.Status != "checked" {
			pending[row.SourceHandle] = "REVIEW_NEEDS_RECHECK"
		}
	}
	resources := map[string]string{}
	for _, r := range e.Resources {
		resources[r.Handle] = r.SourceMessageID
	}
	for _, row := range extraction.ResourceCoverage {
		if row.Status != "read" {
			pending[resources[row.ResourceHandle]] = "EXTRACT_RESOURCE_UNREAD"
		}
	}
	for _, row := range review.ResourceCoverage {
		if row.Status != "checked" {
			pending[resources[row.ResourceHandle]] = "REVIEW_RESOURCE_UNREAD"
		}
	}
	byCandidate := map[string]AbeeTodoExtractCandidate{}
	for _, c := range extraction.Candidates {
		byCandidate[c.CandidateHandle] = c
	}
	hasCoverageGaps := len(pending) > 0
	for _, v := range review.Verdicts {
		if v.Decision != "defer" {
			continue
		}
		c := byCandidate[v.CandidateHandle]
		if hasCoverageGaps && c.Decision != "defer" {
			// Isolate the witnessed coverage gap first. A create proposal
			// deferred only by that gap still needs its own reduced review.
			continue
		}
		// A complete, independently confirmed defer is a normal no-send
		// outcome. It waits for new information, not a technical retry.
		code := "CANDIDATE_NEEDS_RECHECK"
		if c.Decision == "defer" {
			code = repo.AbeeTodoAwaitingClarification
		}
		if pending[c.SourceHandle] == "" || pending[c.SourceHandle] == repo.AbeeTodoAwaitingClarification {
			pending[c.SourceHandle] = code
		}
	}
	for _, v := range review.TaskUpdateVerdicts {
		if v.Decision != "defer" {
			continue
		}
		for _, u := range extraction.TaskUpdates {
			if u.UpdateHandle == v.UpdateHandle && pending[u.SourceHandle] == "" {
				pending[u.SourceHandle] = repo.AbeeTodoAwaitingClarification
			}
		}
	}
	for _, row := range append(append([]AbeeTodoCoverage(nil), extraction.Coverage...), review.Coverage...) {
		if row.ContextLookup == "required" {
			pending[row.SourceHandle] = "TASK_CONTEXT_LOOKUP_REQUIRED"
		}
		if row.ContextLookup == "unresolved" {
			pending[row.SourceHandle] = repo.AbeeTodoAwaitingClarification
		}
	}
	if e.TaskContextLookupComplete && len(review.ApprovedTaskUpdates) == 0 {
		for _, s := range e.Sources {
			if pending[s.Handle] == "" {
				pending[s.Handle] = repo.AbeeTodoAwaitingClarification
			}
		}
	}
	all := make([]larkopenapi.ChatMessage, 0, len(e.sourceNavigation))
	for _, s := range append(append([]AbeeTodoEvidenceSource(nil), e.Sources...), e.ContextSources...) {
		all = append(all, larkopenapi.ChatMessage{MessageID: s.Handle, RootID: s.RootID, ParentID: s.ParentID, ThreadID: s.ThreadID, UpperMessageID: s.UpperMessageID})
	}
	technical := map[string]string{}
	for id, code := range pending {
		if code != repo.AbeeTodoAwaitingClarification {
			technical[id] = code
		}
	}
	propagateAbeeTodoSourceFailures(all, technical)
	propagateAbeeTodoSourceFailures(all, pending)
	for id, code := range pending {
		if technical[id] != "" {
			pending[id] = technical[id]
		} else if code == "DEPENDENCY_UNAVAILABLE" {
			// A dependent business hold still needs new information, not a
			// timer. A witnessed technical gap always keeps retry priority.
			pending[id] = repo.AbeeTodoAwaitingClarification
		}
	}
	// Unresolved old-context resources can affect the whole pack. Preserve that
	// conservative boundary when no explicit parent/family dependency is known.
	primary := map[string]string{}
	for _, s := range e.Sources {
		if code := pending[s.Handle]; code != "" {
			primary[s.Handle] = code
		}
	}
	if len(primary) == 0 && len(pending) > 0 {
		for _, s := range e.Sources {
			primary[s.Handle] = "CONTEXT_NEEDS_RECHECK"
		}
	}
	return primary
}

func partitionAbeeTodoReviewEvidence(e AbeeTodoEvidence, pending map[string]string) AbeeTodoEvidence {
	out := e
	out.UnavailableSources = map[string]string{}
	for id, code := range e.UnavailableSources {
		out.UnavailableSources[id] = code
	}
	for id, code := range pending {
		out.UnavailableSources[id] = code
	}
	all := make([]larkopenapi.ChatMessage, 0, len(e.sourceNavigation))
	for _, s := range append(append([]AbeeTodoEvidenceSource(nil), e.Sources...), e.ContextSources...) {
		all = append(all, larkopenapi.ChatMessage{MessageID: s.Handle, RootID: s.RootID, ParentID: s.ParentID, ThreadID: s.ThreadID, UpperMessageID: s.UpperMessageID})
	}
	propagateAbeeTodoSourceFailures(all, out.UnavailableSources)
	keep := func(rows []AbeeTodoEvidenceSource) []AbeeTodoEvidenceSource {
		kept := make([]AbeeTodoEvidenceSource, 0, len(rows))
		for _, s := range rows {
			if out.UnavailableSources[s.Handle] == "" {
				kept = append(kept, s)
			}
		}
		return kept
	}
	out.Sources = keep(e.Sources)
	out.ContextSources = keep(e.ContextSources)
	out.ReadOnlySourceHandles = nil
	readonly := map[string]bool{}
	for _, id := range e.ReadOnlySourceHandles {
		readonly[id] = true
	}
	for _, s := range append(append([]AbeeTodoEvidenceSource(nil), e.ContextSources...), e.Sources...) {
		if (readonly[s.Handle] || e.parts[s.Handle] != nil) && abeeTodoReadableDeferredContext(s, out.UnavailableSources[s.Handle]) {
			out.ContextSources = append(out.ContextSources, s)
			out.ReadOnlySourceHandles = append(out.ReadOnlySourceHandles, s.Handle)
		}
	}
	sort.Strings(out.ReadOnlySourceHandles)
	sort.Slice(out.ContextSources, func(i, j int) bool {
		if out.ContextSources[i].CreatedAt != out.ContextSources[j].CreatedAt {
			return out.ContextSources[i].CreatedAt < out.ContextSources[j].CreatedAt
		}
		return out.ContextSources[i].Handle < out.ContextSources[j].Handle
	})
	kept := map[string]bool{}
	for _, s := range append(append([]AbeeTodoEvidenceSource(nil), out.Sources...), out.ContextSources...) {
		kept[s.Handle] = true
	}
	out.Resources = nil
	out.resourceFiles = nil
	for i, r := range e.Resources {
		if kept[r.SourceMessageID] {
			out.Resources = append(out.Resources, r)
			out.resourceFiles = append(out.resourceFiles, e.resourceFiles[i])
		}
	}
	out.parts = map[string][]string{}
	out.mentions = map[string]map[string]string{}
	out.sourceNavigation = map[string]larkopenapi.ChatMessage{}
	for _, s := range out.Sources {
		out.parts[s.Handle] = e.parts[s.Handle]
		out.mentions[s.Handle] = e.mentions[s.Handle]
		out.sourceNavigation[s.Handle] = e.sourceNavigation[s.Handle]
	}

	for _, s := range out.ContextSources {
		out.sourceNavigation[s.Handle] = e.sourceNavigation[s.Handle]
	}

	primaryFailures := map[string]string{}
	for id, code := range e.UnavailableSources {
		primaryFailures[id] = code
	}
	for _, s := range e.Sources {
		if code := out.UnavailableSources[s.Handle]; code != "" {
			primaryFailures[s.Handle] = code
		}
	}
	out.UnavailableSources = primaryFailures
	return out
}
