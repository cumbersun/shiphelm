package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"time"

	"github.com/google/uuid"
)

// An existing Task update is separate from a new creation candidate. Its
// machine identity is accepted only from the scoped durable submission ledger.
type AbeeTodoTaskUpdate struct {
	UpdateHandle       string `json:"update_handle"`
	SourceHandle       string `json:"source_handle"`
	Quote              string `json:"quote"`
	TargetItemID       string `json:"target_item_id"`
	TargetSourceHandle string `json:"target_source_handle"`
}

type AbeeTodoTaskUpdateVerdict struct {
	Reason             string `json:"reason"`
	UpdateHandle       string `json:"update_handle"`
	Decision           string `json:"decision"`
	Quote              string `json:"quote"`
	TargetItemID       string `json:"target_item_id"`
	TargetSourceHandle string `json:"target_source_handle"`
}

func validateAbeeTodoTaskUpdates(e AbeeTodoEvidence, updates []AbeeTodoTaskUpdate) error {
	if len(updates) > 20 {
		return fmt.Errorf("too many existing Task updates")
	}
	primary := map[string]AbeeTodoEvidenceSource{}
	all := map[string]AbeeTodoEvidenceSource{}
	for _, s := range e.Sources {
		primary[s.Handle] = s
		all[s.Handle] = s
	}
	for _, s := range e.ContextSources {
		all[s.Handle] = s
	}
	seen := map[string]bool{}
	for _, u := range updates {
		fail := func(message string) error {
			return &abeeTodoSourceContractError{SourceHandle: u.SourceHandle, Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: message}
		}
		s, ok := primary[u.SourceHandle]
		target, exists := all[u.TargetSourceHandle]
		if !ok || !exists || u.SourceHandle == u.TargetSourceHandle || u.UpdateHandle == "" || seen[u.UpdateHandle] || strings.TrimSpace(u.Quote) == "" || s.UpperMessageID != "" || s.FromOtherChat || target.FromOtherChat || target.UpperMessageID != "" || e.UnavailableSources[s.Handle] != "" || e.UnavailableSources[target.Handle] != "" {
			return fail("existing Task update requires distinct available current and original sources")
		}
		if _, err := uuid.Parse(u.TargetItemID); err != nil {
			return fail("existing Task target is not a durable item identity")
		}
		for _, id := range e.ReadOnlySourceHandles {
			if id == u.SourceHandle {
				return fail("background source cannot update Task")
			}
		}
		matched, authorized := false, false
		for _, a := range e.priorSubmittedActions {
			if a.ItemID != u.TargetItemID || a.SourceMessageID != u.TargetSourceHandle || a.SourceVersion != target.Version || a.LocalStatus != "CREATED" {
				continue
			}
			matched = true
			authorized = s.SenderOpenID != "" && (s.SenderOpenID == target.SenderOpenID || s.SenderOpenID == a.AssigneeOpenID)
			for _, id := range a.AssigneeOpenIDs {
				authorized = authorized || (s.SenderOpenID != "" && s.SenderOpenID == id)
			}
		}
		if !matched || !authorized {
			return fail("existing Task update has no exact current receipt or authorized author")
		}
		grounded := false
		for _, part := range e.parts[s.Handle] {
			grounded = grounded || strings.Contains(part, u.Quote)
		}
		if !grounded {
			return fail("existing Task supplement quote is not grounded in its own source")
		}
		seen[u.UpdateHandle] = true
	}
	return nil
}

func validateAbeeTodoTaskUpdateReview(e AbeeTodoEvidence, ex AbeeTodoExtraction, review *AbeeTodoReview, coverage map[string]string) error {
	if len(review.TaskUpdateVerdicts) != len(ex.TaskUpdates) {
		return fmt.Errorf("existing Task updates require complete independent verdicts")
	}
	if err := validateAbeeTodoTaskUpdates(e, ex.TaskUpdates); err != nil {
		return err
	}
	byHandle := map[string]AbeeTodoTaskUpdate{}
	for _, u := range ex.TaskUpdates {
		byHandle[u.UpdateHandle] = u
	}
	seen := map[string]bool{}
	for _, v := range review.TaskUpdateVerdicts {
		u, ok := byHandle[v.UpdateHandle]
		if !ok || seen[v.UpdateHandle] || strings.TrimSpace(v.Reason) == "" || (v.Decision != "accept" && v.Decision != "defer" && v.Decision != "reject") || v.Quote != u.Quote || v.TargetItemID != u.TargetItemID || v.TargetSourceHandle != u.TargetSourceHandle {
			return fmt.Errorf("independent existing Task target or quote disagrees")
		}
		seen[v.UpdateHandle] = true
		if v.Decision == "accept" {
			if coverage[u.SourceHandle] != "checked" {
				return &abeeTodoSourceContractError{SourceHandle: u.SourceHandle, Code: "REVIEW_SOURCE_CONTRACT_INVALID", Message: "existing Task update source was not independently checked"}
			}
			review.ApprovedTaskUpdates = append(review.ApprovedTaskUpdates, u)
		}
	}
	return nil
}

// PlanAbeeTodoTaskUpdates retains the audited follow-up separately from creation
// intents. The repository will freeze the actual existing Task snapshot atomically.
func PlanAbeeTodoTaskUpdates(e AbeeTodoEvidence, r AbeeTodoReview, in AbeeTodoAgentRunInput) ([]repo.AbeeTodoSupplementSubmission, error) {
	if len(r.ApprovedTaskUpdates) == 0 {
		return nil, nil
	}
	if !r.Ready || r.RecognizedAt.IsZero() || !validAbeeTodoReviewDigest(r.ResultDigest) || !validAbeeTodoRunInput(in) || in.SourceEditMessageID != "" {
		return nil, fmt.Errorf("existing Task updates require a fresh independent ordinary review")
	}
	if err := validateAbeeTodoTaskUpdates(e, r.ApprovedTaskUpdates); err != nil {
		return nil, err
	}
	proof, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	sources := map[string]AbeeTodoEvidenceSource{}
	for _, s := range append(append([]AbeeTodoEvidenceSource(nil), e.Sources...), e.ContextSources...) {
		sources[s.Handle] = s
	}
	var out []repo.AbeeTodoSupplementSubmission
	for _, u := range r.ApprovedTaskUpdates {
		audited := false
		for _, v := range r.TaskUpdateVerdicts {
			audited = audited || (v.UpdateHandle == u.UpdateHandle && v.Decision == "accept" && v.TargetItemID == u.TargetItemID && v.TargetSourceHandle == u.TargetSourceHandle && v.Quote == u.Quote)
		}
		if !audited {
			return nil, fmt.Errorf("existing Task update lost independent target agreement")
		}
		source := sources[u.SourceHandle]
		target := sources[u.TargetSourceHandle]
		created, err := time.Parse(time.RFC3339, source.CreatedAt)
		if err != nil {
			return nil, err
		}
		schedule, err := PrepareAbeeTodoSchedule(created, r.RecognizedAt, source.SenderOpenID, "", "")
		if err != nil {
			return nil, err
		}
		if in.RunKind == "daily" {
			schedule.CreateAfter, err = abeeTodoReviewedBatchCreateAfter(e, in, r.RecognizedAt)
			if err != nil {
				return nil, err
			}
		}
		if in.RunKind == "debug" {
			if in.DebugCreateDelay != 0 {
				if !validAbeeQCDuration(in.DebugCreateDelay) {
					return nil, fmt.Errorf("invalid supplement buffer")
				}
				schedule.CreateAfter = r.RecognizedAt.Add(in.DebugCreateDelay)
			} else {
				schedule.CreateAfter = in.DebugCreateAfter
			}
		}
		if !schedule.CreateAfter.After(r.RecognizedAt) {
			return nil, fmt.Errorf("supplement requires complete review buffer")
		}
		out = append(out, repo.AbeeTodoSupplementSubmission{UpdateHandle: u.UpdateHandle, TargetItemID: u.TargetItemID, TargetSourceMessageID: u.TargetSourceHandle, TargetSourceVersion: target.Version, SourceMessageID: u.SourceHandle, SourceVersion: source.Version, SourceSenderOpenID: source.SenderOpenID, DescriptionAddition: "补充原文：" + readableAbeeTodoMentionText(u.Quote, source.Mentions), EvidenceJSON: proof, RecognizedAt: r.RecognizedAt, CreateAfter: schedule.CreateAfter})
	}
	return out, nil
}
