package logic

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

type AbeeTodoReviewVerdict struct {
	DeadlineResource         *AbeeTodoDeadlineResource    `json:"deadline_resource,omitempty"`
	DeadlineSource           *AbeeTodoSupplement          `json:"deadline_source,omitempty"`
	Supplements              []AbeeTodoSupplement         `json:"supplements,omitempty"`
	AssigneeRefs             []string                     `json:"assignee_refs,omitempty"`
	ContextIndependenceQuote string                       `json:"context_independence_quote,omitempty"`
	Execution                *AbeeTodoExecutionParameters `json:"execution,omitempty"`

	CandidateHandle    string                      `json:"candidate_handle"`
	Decision           string                      `json:"decision"`
	EvidenceQuote      string                      `json:"evidence_quote"`
	Reason             string                      `json:"reason"`
	DeadlineScopeQuote string                      `json:"deadline_scope_quote,omitempty"`
	DependencyQuote    string                      `json:"dependency_quote,omitempty"`
	Deadline           *AbeeTodoDeadlineParameters `json:"deadline,omitempty"`
}

type AbeeTodoReview struct {
	extractionProposal  *AbeeTodoExtraction
	TaskUpdateVerdicts  []AbeeTodoTaskUpdateVerdict `json:"task_update_verdicts,omitempty"`
	ApprovedTaskUpdates []AbeeTodoTaskUpdate        `json:"-"`
	PendingSources      map[string]string           `json:"-"`
	DeferredCandidates  []AbeeTodoExtractCandidate  `json:"-"`
	verifiedObjects     map[string]abeeTodoVerifiedObject
	referenceFollowups  map[string]abeeTodoReferenceFollowup
	dropped             []abeeTodoDroppedObject
	SchemaVersion       string                     `json:"schema_version"`
	Coverage            []AbeeTodoCoverage         `json:"coverage"`
	ResourceCoverage    []AbeeTodoResourceCoverage `json:"resource_coverage,omitempty"`
	Verdicts            []AbeeTodoReviewVerdict    `json:"verdicts"`
	Ready               bool                       `json:"-"`
	Accepted            []AbeeTodoExtractCandidate `json:"-"`
	ResultDigest        string                     `json:"-"`
	RecognizedAt        time.Time                  `json:"-"`
	AlreadyReviewed     bool                       `json:"-"`
	AlreadySubmitted    bool                       `json:"-"`
}

// ValidateAbeeTodoReview requires an independent verdict for every proposal
// and a separate check of every source, including messages the extractor marked
// none. Unchecked sources and their dependency families never execute; in
// isolation mode independently checked siblings retain their validated receipt.
func ValidateAbeeTodoReview(evidence AbeeTodoEvidence, extraction AbeeTodoExtraction, raw []byte) (AbeeTodoReview, error) {
	var review AbeeTodoReview
	decoder := json.NewDecoder(strings.NewReader(abeeAgentJSONPayload(string(raw))))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&review); err != nil {
		return review, fmt.Errorf("decode Abee TODO review: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return review, fmt.Errorf("Abee TODO review has trailing data")
	}
	if review.SchemaVersion != extraction.SchemaVersion || (review.SchemaVersion != "1" && review.SchemaVersion != "2") || review.Coverage == nil || review.Verdicts == nil || len(review.Coverage) != len(evidence.Sources) || len(review.Verdicts) != len(extraction.Candidates) {
		return review, fmt.Errorf("Abee TODO review has invalid schema or coverage size")
	}
	if err := validateAbeeTodoResourceCoverage(evidence, review.ResourceCoverage, "checked", "needs_recheck"); err != nil {
		return review, fmt.Errorf("Abee TODO review resource coverage: %w", err)
	}
	covered := map[string]bool{}
	statusBySource := map[string]string{}
	ready := true
	resourceCoverageReady := true
	for _, row := range extraction.Coverage {
		if row.Status == "defer" {
			ready = false
		}
	}
	for _, row := range extraction.ResourceCoverage {
		if row.Status != "read" {
			resourceCoverageReady = false
			ready = false
		}
	}
	for _, row := range review.ResourceCoverage {
		if row.Status != "checked" {
			resourceCoverageReady = false
			ready = false
		}
	}
	for _, row := range review.Coverage {
		if err := validateAbeeTodoContextLookup(evidence, row.ContextLookup); err != nil {
			return review, err
		}
		if evidence.parts[row.SourceHandle] == nil || covered[row.SourceHandle] || (row.Status != "checked" && row.Status != "missing_action" && row.Status != "needs_recheck") {
			return review, fmt.Errorf("Abee TODO review has invalid source coverage")
		}
		covered[row.SourceHandle] = true
		statusBySource[row.SourceHandle] = row.Status
		if row.Status != "checked" {
			ready = false
		}
	}
	resourceSources := map[string]string{}
	for _, resource := range evidence.Resources {
		resourceSources[resource.Handle] = resource.SourceMessageID
	}
	for _, row := range review.ResourceCoverage {
		if row.Status != "needs_recheck" {
			continue
		}
		if status, exists := statusBySource[resourceSources[row.ResourceHandle]]; exists {
			if status != "needs_recheck" {
				return review, fmt.Errorf("Abee TODO unchecked resource source is not marked for recheck")
			}
		} else {
			for _, status := range statusBySource {
				if status != "needs_recheck" {
					return review, fmt.Errorf("Abee TODO unchecked context resource did not defer current sources")
				}
			}
		}
	}
	byCandidate := map[string]AbeeTodoExtractCandidate{}
	for _, candidate := range extraction.Candidates {
		byCandidate[candidate.CandidateHandle] = candidate
	}
	coverageReady := ready
	seen := map[string]bool{}
	for _, verdict := range review.Verdicts {
		candidate, ok := byCandidate[verdict.CandidateHandle]
		if !ok || seen[verdict.CandidateHandle] || (verdict.Decision != "accept" && verdict.Decision != "defer" && verdict.Decision != "reject") || strings.TrimSpace(verdict.Reason) == "" || strings.TrimSpace(verdict.EvidenceQuote) == "" {
			return review, fmt.Errorf("Abee TODO review has invalid verdict")
		}
		seen[verdict.CandidateHandle] = true
		grounded := false
		for _, part := range evidence.parts[candidate.SourceHandle] {
			if strings.Contains(part, verdict.EvidenceQuote) {
				grounded = true
				break
			}
		}
		if !grounded {
			return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "Abee TODO review quote is absent from source"}
		}
		if verdict.Decision == "defer" {
			review.DeferredCandidates = append(review.DeferredCandidates, candidate)
			ready = false
		}
		if verdict.Decision == "accept" {
			if !sameAbeeTodoSupplements(candidate.Supplements, verdict.Supplements) {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent supplements disagree"}
			}
			for _, supplement := range candidate.Supplements {
				if statusBySource[supplement.SourceHandle] != "checked" {
					return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "supplementary source is not independently checked"}
				}
			}
			candidate.reviewedSupplements = len(candidate.Supplements) > 0
			if err := validateAbeeTodoContextIndependence(evidence, candidate.SourceHandle, verdict.ContextIndependenceQuote, "create"); err != nil {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: err.Error()}
			}
			if candidate.ContextIndependenceQuote != verdict.ContextIndependenceQuote {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent unavailable-context judgment does not match candidate"}
			}
			if err := validateAbeeTodoExecution(verdict.Execution, "create", evidence.parts[candidate.SourceHandle]); err != nil {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: err.Error()}
			}
			if !sameAbeeTodoExecution(candidate.Execution, verdict.Execution) {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent execution parameters disagree"}
			}
			candidate.reviewedExecution = candidate.Execution != nil
			if !sameAbeeTodoDeadlineSource(candidate.DeadlineSource, verdict.DeadlineSource) {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent deadline correction source disagrees"}
			}
			if err := validateAbeeTodoDeadlineSource(evidence, candidate); err != nil {
				return review, err
			}
			candidate.reviewedDeadlineSource = candidate.DeadlineSource != nil
			if !sameAbeeTodoDeadlineResource(candidate.DeadlineResource, verdict.DeadlineResource) {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent image deadline evidence disagrees"}
			}
			if err := validateAbeeTodoDeadlineResource(evidence, candidate); err != nil {
				return review, err
			}
			if candidate.DeadlineResource != nil {
				h := candidate.DeadlineResource.ResourceHandle
				if !abeeTodoResourceHasStatus(extraction.ResourceCoverage, h, "read") || !abeeTodoResourceHasStatus(review.ResourceCoverage, h, "checked") {
					return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "image deadline was not independently checked"}
				}
				candidate.reviewedDeadlineResource = true
			}

			deadlineParts, _ := abeeTodoDeadlineEvidence(evidence, candidate)
			if err := validateAbeeTodoDeadlineParameters(verdict.Deadline, candidate.DueText, candidate.Decision, deadlineParts, review.SchemaVersion == "2"); err != nil {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: err.Error()}
			}
			if (candidate.Deadline == nil) != (verdict.Deadline == nil) || (candidate.Deadline != nil && *candidate.Deadline != *verdict.Deadline) {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent deadline parameters disagree"}
			}
			candidate.reviewedDeadline = candidate.Deadline != nil
			if len(candidate.AssigneeRefs) > 0 || len(verdict.AssigneeRefs) > 0 {
				if !abeeTodoSameRefs(candidate.AssigneeRefs, verdict.AssigneeRefs) {
					return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent assignees disagree"}
				}
				candidate.reviewedOwners = true
			}
			if candidate.Decision != "create" || candidate.AssigneeKind == "unresolved" {
				return review, fmt.Errorf("Abee TODO review cannot accept deferred candidate")
			}
			if candidate.DeadlineScopeQuote != verdict.DeadlineScopeQuote && !sameAbeeTodoGroundedScope(evidence.parts[candidate.SourceHandle], candidate.DeadlineScopeQuote, verdict.DeadlineScopeQuote) {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent deadline scope does not match candidate"}
			}
			if candidate.DependencyQuote != verdict.DependencyQuote {
				return review, &abeeTodoSourceContractError{SourceHandle: candidate.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "independent handoff quote does not match candidate"}
			}
			candidate.reviewedDependency = candidate.DependencyQuote != ""
			candidate.reviewedDeadlineScope = candidate.DeadlineScopeQuote != ""
			review.Accepted = append(review.Accepted, candidate)
		}
	}
	if evidence.TaskContextLookupTruncated && len(extraction.TaskUpdates) > 0 {
		return review, fmt.Errorf("incomplete existing Task lookup cannot prove unique target")
	}
	if err := validateAbeeTodoTaskUpdateReview(evidence, extraction, &review, statusBySource); err != nil {
		return review, err
	}
	for _, v := range review.TaskUpdateVerdicts {
		if v.Decision == "defer" {
			ready = false
		}
	}
	for _, row := range review.Coverage {
		if row.ContextLookup != "" {
			ready = false
		}
	}
	if evidence.TaskContextLookupComplete && len(review.ApprovedTaskUpdates) == 0 {
		ready = false
	}
	for _, row := range extraction.Coverage {
		if row.ContextLookup != "" {
			ready = false
		}
	}
	if !ready {
		review.PendingSources = abeeTodoReviewPendingSources(evidence, extraction, review)
		if evidence.isolationEnabled && resourceCoverageReady {
			// Retain the first independent receipt for checked sources. Pending
			// coverage already includes linked source families; those cannot run.
			// With full coverage, a deferred action still does not revoke a
			// distinct accepted action in the same readable message.
			kept := review.Accepted[:0]
			for _, candidate := range review.Accepted {
				if coverageReady || review.PendingSources[candidate.SourceHandle] == "" {
					kept = append(kept, candidate)
				}
			}
			review.Accepted = kept
			updates := review.ApprovedTaskUpdates[:0]
			for _, update := range review.ApprovedTaskUpdates {
				if review.PendingSources[update.SourceHandle] == "" {
					updates = append(updates, update)
				}
			}
			review.ApprovedTaskUpdates = updates
			ready = len(kept) > 0 || len(updates) > 0
		} else {
			review.Accepted = nil
			review.ApprovedTaskUpdates = nil
		}
	}
	review.Ready = ready
	return review, nil
}

// Only sentence-boundary punctuation may vary. Both complete anchors must still
// occur verbatim in this source; dates, wording and the frozen candidate quote
// are never rewritten or inferred from the normalization.
func sameAbeeTodoGroundedScope(parts []string, a, b string) bool {
	if a == "" || b == "" || strings.Trim(a, " \t\r\n。；;，,") != strings.Trim(b, " \t\r\n。；;，,") {
		return false
	}
	grounded := func(q string) bool {
		for _, p := range parts {
			if strings.Contains(p, q) {
				return true
			}
		}
		return false
	}
	return grounded(a) && grounded(b)
}
