package logic

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

type AbeeTodoProcessResult struct {
	ResourceFailures map[string]string
	RunID            string
	Disposition      string
	Items            []repo.AbeeTodoItem
}

// ProcessAbeeTodoEvidence is the single local path from frozen evidence to
// durable creation intents. It does not call Lark Task or publish a group card.
func ProcessAbeeTodoEvidence(ctx context.Context, membership abeeTodoMembershipReader,
	sources abeeTodoSourceReader, runs abeeTodoRunStore, items abeeTodoReviewedSubmissionStore,
	extractor, reviewer abeeTodoAgentAsker, evidence AbeeTodoEvidence,
	input AbeeTodoAgentRunInput, now func() time.Time) (AbeeTodoProcessResult, error) {
	ctx = withAbeeTodoExpertBudget(ctx, input.ExpertCallsPerRun)
	if evidence.isolationEnabled {
		if reader, ok := items.(interface {
			SubmittedSourceActions(context.Context, string, string, string, string, string, int, []string) ([]repo.AbeeTodoSubmittedAction, error)
		}); ok {
			var ids []string
			for _, source := range append(append([]AbeeTodoEvidenceSource(nil), evidence.Sources...), evidence.ContextSources...) {
				ids = append(ids, source.Handle)
			}
			actions, e := reader.SubmittedSourceActions(ctx, input.Environment, input.AppID, evidence.ChatID, input.RunKind, input.DebugRunID, evidence.MembershipGeneration, ids)
			if e != nil {
				return AbeeTodoProcessResult{}, e
			}
			evidence.priorSubmittedActions = actions
		}
	}
	if evidence.isolationEnabled && len(evidence.RetrySourceHandles) > 0 {
		if reader, ok := items.(interface {
			SubmittedCandidateReceipts(context.Context, string, string, string, string, string, int, []string) (map[string][]repo.AbeeTodoCandidateReceipt, error)
		}); ok {
			ids := make([]string, 0, len(evidence.Sources))
			for _, source := range evidence.Sources {
				ids = append(ids, source.Handle)
			}
			receipts, e := reader.SubmittedCandidateReceipts(ctx, input.Environment, input.AppID, evidence.ChatID, input.RunKind, input.DebugRunID, evidence.MembershipGeneration, ids)
			if e != nil {
				return AbeeTodoProcessResult{}, e
			}
			for _, source := range evidence.Sources {
				for _, c := range receipts[source.Handle] {
					if c.SourceVersion == source.Version {
						evidence.priorCandidateQuotes = append(evidence.priorCandidateQuotes, abeeTodoPriorCandidateQuote{SourceHandle: source.Handle, EvidenceQuote: c.EvidenceQuote})
					}
				}
			}
		}
	}
	review, runID, err := RunAbeeTodoReviewedWindow(ctx, membership, sources, runs, extractor, reviewer, evidence, input, now)
	if err != nil {
		if next, ok := isolateAbeeTodoSourceRevision(evidence, review, err); ok && input.ReviewFailures != nil && input.ExpectedRunID == "" {
			return resumeAbeeTodoSourceRevision(ctx, membership, sources, runs, items, extractor, reviewer, evidence, next, review, runID, input, now)
		}
		return AbeeTodoProcessResult{RunID: runID}, err
	}
	result := AbeeTodoProcessResult{RunID: runID, ResourceFailures: evidence.UnavailableSources}
	if review.AlreadySubmitted {
		result.Disposition = "already_submitted"
		return result, nil
	}

	if review.Ready && len(review.PendingSources) > 0 {
		if input.ReviewFailures == nil {
			return result, fmt.Errorf("partial review requires durable pending actions")
		}
		start, _ := time.Parse(time.RFC3339, evidence.WindowStart)
		end, _ := time.Parse(time.RFC3339, evidence.WindowEnd)
		if err := input.ReviewFailures.RecordResourceFailures(ctx, repo.AbeeTodoResourceRetry{Environment: input.Environment, AppID: input.AppID, ChatID: evidence.ChatID, MembershipGeneration: evidence.MembershipGeneration, RunKind: input.RunKind, DebugRunID: input.DebugRunID, WindowStart: start, WindowEnd: end}, review.PendingSources); err != nil {
			return result, err
		}
		result.ResourceFailures = map[string]string{}
		for id, code := range evidence.UnavailableSources {
			result.ResourceFailures[id] = code
		}
		for id, code := range review.PendingSources {
			result.ResourceFailures[id] = code
		}
	}
	if !review.Ready {
		if evidence.isolationEnabled && len(review.PendingSources) > 0 && input.ReviewFailures != nil {
			start, _ := time.Parse(time.RFC3339, evidence.WindowStart)
			end, _ := time.Parse(time.RFC3339, evidence.WindowEnd)
			scope := repo.AbeeTodoResourceRetry{Environment: input.Environment, AppID: input.AppID, ChatID: evidence.ChatID, MembershipGeneration: evidence.MembershipGeneration, RunKind: input.RunKind, DebugRunID: input.DebugRunID, WindowStart: start, WindowEnd: end}
			if err := input.ReviewFailures.RecordResourceFailures(ctx, scope, review.PendingSources); err != nil {
				return result, err
			}
			reduced := partitionAbeeTodoReviewEvidence(evidence, review.PendingSources)
			result.ResourceFailures = reduced.UnavailableSources
			if len(reduced.Sources) < len(evidence.Sources) {
				return ProcessAbeeTodoEvidence(ctx, membership, sources, runs, items, extractor, reviewer, reduced, input, now)
			}
		}
		result.Disposition = "deferred"
		return result, nil
	}
	if evidence.isolationEnabled {
		if reader, ok := items.(interface {
			SubmittedSourceVersions(context.Context, string, string, string, string, string, int, []string) (map[string]string, error)
		}); ok {
			var ids []string
			for _, source := range evidence.Sources {
				ids = append(ids, source.Handle)
			}
			prior, readErr := reader.SubmittedSourceVersions(ctx, input.Environment, input.AppID, evidence.ChatID, input.RunKind, input.DebugRunID, evidence.MembershipGeneration, ids)
			if readErr != nil {
				return result, readErr
			}
			var ledger map[string][]repo.AbeeTodoCandidateReceipt
			if reader, ok := items.(interface {
				SubmittedCandidateReceipts(context.Context, string, string, string, string, string, int, []string) (map[string][]repo.AbeeTodoCandidateReceipt, error)
			}); ok {
				ledger, readErr = reader.SubmittedCandidateReceipts(ctx, input.Environment, input.AppID, evidence.ChatID, input.RunKind, input.DebugRunID, evidence.MembershipGeneration, ids)
				if readErr != nil {
					return result, readErr
				}
			}
			var planned []repo.AbeeTodoSubmission
			if len(review.Accepted) > 0 {
				var planErr error
				planned, planErr = PlanAbeeTodoReviewedRun(evidence, review, input)
				if planErr != nil {
					return result, planErr
				}
			}
			byHandle := map[string]repo.AbeeTodoItem{}
			for _, submission := range planned {
				byHandle[submission.CandidateHandle] = submission.Item
			}
			pendingReconciliation := map[string]string{}
			kept := make([]AbeeTodoExtractCandidate, 0, len(review.Accepted))
			for _, candidate := range review.Accepted {
				if prior[candidate.SourceHandle] == "" {
					kept = append(kept, candidate)
					continue
				}
				if len(ledger[candidate.SourceHandle]) == 0 {
					continue
				}
				version := ""
				for _, source := range evidence.Sources {
					if source.Handle == candidate.SourceHandle {
						version = source.Version
						break
					}
				}
				if _, e := repo.MatchAbeeTodoCandidateReceipt(ledger[candidate.SourceHandle], version, candidate.EvidenceQuote, byHandle[candidate.CandidateHandle]); e == nil {
					kept = append(kept, candidate)
				} else {
					pendingReconciliation[candidate.SourceHandle] = "CANDIDATE_RECONCILIATION_REQUIRED"
				}
			}
			if len(pendingReconciliation) > 0 {
				return resumeAbeeTodoReconciliation(ctx, membership, sources, runs, items, extractor, reviewer, evidence, review, runID, input, now, pendingReconciliation)
			}
			review.Accepted = kept
			if len(review.Accepted) == 0 && len(review.ApprovedTaskUpdates) == 0 {
				digest, digestErr := evidence.Digest()
				if digestErr != nil {
					return result, digestErr
				}
				if _, recordErr := runs.RecordReview(ctx, runID, input.Environment, input.AppID, digest, review.ResultDigest, "no_todo"); recordErr != nil {
					return result, recordErr
				}
			}
		}
	}
	if len(review.Accepted) == 0 && len(review.ApprovedTaskUpdates) == 0 {
		result.Disposition = "no_todo"
		return result, nil
	}
	accepted, err := SubmitAbeeTodoReviewedWindow(ctx, membership, sources, items, evidence, review, runID, input, now)
	if err != nil {
		var conflict *repo.AbeeTodoSourceReconciliationError
		if evidence.isolationEnabled && input.ReviewFailures != nil && errors.As(err, &conflict) {
			return resumeAbeeTodoReconciliation(ctx, membership, sources, runs, items, extractor, reviewer, evidence, review, runID, input, now, map[string]string{conflict.SourceMessageID: "CANDIDATE_RECONCILIATION_REQUIRED"})
		}
		if next, ok := isolateAbeeTodoSourceRevision(evidence, review, err); ok && input.ReviewFailures != nil && input.ExpectedRunID == "" {
			return resumeAbeeTodoSourceRevision(ctx, membership, sources, runs, items, extractor, reviewer, evidence, next, review, runID, input, now)
		}
		return result, err
	}
	result.Disposition, result.Items = "submitted", accepted
	return result, nil
}

// Remove a witnessed changed primary source and its explicit dependency family.
// New evidence gets a new run and a real independent audit. Never promote an
// old acceptance by merely replacing its digest or skipping a freshness gate.
func isolateAbeeTodoSourceRevision(e AbeeTodoEvidence, r AbeeTodoReview, cause error) (AbeeTodoEvidence, bool) {
	var revision *abeeTodoSourceRevisionError
	if !e.isolationEnabled || r.extractionProposal == nil || !errors.As(cause, &revision) || e.parts[revision.SourceHandle] == nil {
		return AbeeTodoEvidence{}, false
	}
	pending := map[string]string{revision.SourceHandle: revision.Code}
	for _, family := range abeeTodoReviewPacks(e, *r.extractionProposal, 1) {
		for _, id := range family {
			if id == revision.SourceHandle {
				for _, related := range family {
					pending[related] = revision.Code
				}
				break
			}
		}
	}
	next := partitionAbeeTodoReviewEvidence(e, pending)
	if len(next.Sources) >= len(e.Sources) {
		return AbeeTodoEvidence{}, false
	}
	ids := make([]string, 0, len(next.Sources))
	for _, s := range next.Sources {
		ids = append(ids, s.Handle)
	}
	// This helper only projects structured fields. Validation below still
	// enforces every source quote, identity, resource and coverage constraint.
	_, seed, _, err := abeeTodoReviewPack(e, *r.extractionProposal, ids, []byte(`{}`))
	if err != nil {
		return AbeeTodoEvidence{}, false
	}
	keptResources := map[string]bool{}
	for _, resource := range next.Resources {
		keptResources[resource.Handle] = true
	}
	seed.ResourceCoverage = nil
	for _, row := range r.extractionProposal.ResourceCoverage {
		if keptResources[row.ResourceHandle] {
			seed.ResourceCoverage = append(seed.ResourceCoverage, row)
		}
	}
	next.extractionSeed = &seed
	return next, true
}

func resumeAbeeTodoSourceRevision(ctx context.Context, membership abeeTodoMembershipReader, sources abeeTodoSourceReader, runs abeeTodoRunStore,
	items abeeTodoReviewedSubmissionStore, extractor, reviewer abeeTodoAgentAsker, original, next AbeeTodoEvidence, review AbeeTodoReview, runID string,
	input AbeeTodoAgentRunInput, now func() time.Time) (AbeeTodoProcessResult, error) {
	// Changed text might cancel other work without a thread link. The new
	// independent audit must see the actual revision in a truthful new window.
	fresh, failed, err := refreshAbeeTodoRevisionContext(ctx, membership, sources, original, next, review, input, now)
	if err != nil {
		return AbeeTodoProcessResult{RunID: runID}, err
	}
	start, _ := time.Parse(time.RFC3339, original.WindowStart)
	end, _ := time.Parse(time.RFC3339, original.WindowEnd)
	if err := input.ReviewFailures.RecordResourceFailures(ctx, repo.AbeeTodoResourceRetry{Environment: input.Environment, AppID: input.AppID, ChatID: original.ChatID, MembershipGeneration: original.MembershipGeneration, RunKind: input.RunKind, DebugRunID: input.DebugRunID, WindowStart: start, WindowEnd: end}, failed); err != nil {
		return AbeeTodoProcessResult{RunID: runID}, err
	}
	if writer, ok := runs.(interface {
		RecordDeferredSources(context.Context, string, string, string, map[string]string) error
	}); ok {
		if err := writer.RecordDeferredSources(ctx, runID, input.Environment, input.AppID, failed); err != nil {
			return AbeeTodoProcessResult{RunID: runID}, err
		}
	}
	digest, err := original.Digest()
	if err != nil {
		return AbeeTodoProcessResult{RunID: runID}, err
	}
	if _, err := runs.RecordReview(ctx, runID, input.Environment, input.AppID, digest, review.ResultDigest, "deferred"); err != nil {
		return AbeeTodoProcessResult{RunID: runID}, err
	}
	if len(fresh.Sources) == 0 {
		return AbeeTodoProcessResult{RunID: runID, Disposition: "deferred", ResourceFailures: failed}, nil
	}
	fresh.recoveryParentRunID = runID
	result, err := ProcessAbeeTodoEvidence(ctx, membership, sources, runs, items, extractor, reviewer, fresh, input, now)
	if result.ResourceFailures == nil {
		result.ResourceFailures = map[string]string{}
	}
	for id, code := range failed {
		result.ResourceFailures[id] = code
	}
	return result, err
}

// Reconcile a source family separately; independently reviewed unrelated work
// receives a reduced full review, never an invented acceptance or new source.
func resumeAbeeTodoReconciliation(ctx context.Context, membership abeeTodoMembershipReader, sources abeeTodoSourceReader, runs abeeTodoRunStore,
	items abeeTodoReviewedSubmissionStore, extractor, reviewer abeeTodoAgentAsker, evidence AbeeTodoEvidence, review AbeeTodoReview, runID string,
	input AbeeTodoAgentRunInput, now func() time.Time, pending map[string]string) (AbeeTodoProcessResult, error) {
	if input.ReviewFailures == nil {
		return AbeeTodoProcessResult{RunID: runID}, repo.ErrAbeeTodoSourceReconciliation
	}
	if review.extractionProposal != nil {
		for _, family := range abeeTodoReviewPacks(evidence, *review.extractionProposal, 1) {
			blocked := false
			for _, id := range family {
				if pending[id] != "" {
					blocked = true
				}
			}
			if blocked {
				for _, id := range family {
					pending[id] = "CANDIDATE_RECONCILIATION_REQUIRED"
				}
			}
		}
	}
	reduced := partitionAbeeTodoReviewEvidence(evidence, pending)
	start, _ := time.Parse(time.RFC3339, evidence.WindowStart)
	end, _ := time.Parse(time.RFC3339, evidence.WindowEnd)
	if err := input.ReviewFailures.RecordResourceFailures(ctx, repo.AbeeTodoResourceRetry{Environment: input.Environment, AppID: input.AppID, ChatID: evidence.ChatID, MembershipGeneration: evidence.MembershipGeneration, RunKind: input.RunKind, DebugRunID: input.DebugRunID, WindowStart: start, WindowEnd: end}, reduced.UnavailableSources); err != nil {
		return AbeeTodoProcessResult{RunID: runID}, err
	}
	digest, err := evidence.Digest()
	if err != nil {
		return AbeeTodoProcessResult{RunID: runID}, err
	}
	if _, err = runs.RecordReview(ctx, runID, input.Environment, input.AppID, digest, review.ResultDigest, "deferred"); err != nil {
		return AbeeTodoProcessResult{RunID: runID}, err
	}
	if len(reduced.Sources) == 0 || len(reduced.Sources) >= len(evidence.Sources) {
		return AbeeTodoProcessResult{RunID: runID, Disposition: "deferred", ResourceFailures: reduced.UnavailableSources}, nil
	}
	return ProcessAbeeTodoEvidence(ctx, membership, sources, runs, items, extractor, reviewer, reduced, input, now)
}
