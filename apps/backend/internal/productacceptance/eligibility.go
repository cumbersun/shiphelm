package productacceptance

import (
	"sort"
	"time"
)

type PDTaskEvidence struct {
	ID          string
	CompletedAt *time.Time
	SnapshotID  string
}
type EligibilityInput struct {
	RequirementType string
	Grade           int
	BusinessID      string
	PrimaryPDs      []string
	PrimaryPDValid  bool
	Tasks           []PDTaskEvidence
}
type Eligibility struct {
	State       string    `json:"state"`
	Reason      string    `json:"reason,omitempty"`
	PD          string    `json:"executionPdId,omitempty"`
	CompletedAt time.Time `json:"pdCompletedAt"`
	SnapshotIDs []string  `json:"snapshotIds"`
}

// EvaluateEligibility never infers a primary PD from a task or report actor.
// Caller supplies explicit requirement-participant identity and immutable
// report evidence. Invalid candidates never acquire participation receipts.
func EvaluateEligibility(in EligibilityInput) Eligibility {
	out := Eligibility{State: "paused", SnapshotIDs: []string{}}
	if in.RequirementType != "PRODUCT" {
		out.State = "excluded"
		out.Reason = "requirement_type_not_product"
		return out
	}
	if len(in.Tasks) == 0 {
		out.Reason = "no_test_pd_tasks"
		return out
	}
	for _, task := range in.Tasks {
		if task.CompletedAt == nil || task.CompletedAt.IsZero() {
			out.Reason = "test_pd_tasks_incomplete"
			return out
		}
		if task.CompletedAt.After(out.CompletedAt) {
			out.CompletedAt = task.CompletedAt.UTC()
		}
	}
	if in.Grade == 1 {
		out.State = "excluded"
		out.Reason = "grade_l1"
		return out
	}
	out.State = "quarantined"
	if in.Grade < 2 || in.Grade > 4 {
		out.Reason = "grade_invalid"
		return out
	}
	if in.BusinessID == "" {
		out.Reason = "business_missing"
		return out
	}
	primary := map[string]bool{}
	for _, id := range in.PrimaryPDs {
		if id != "" {
			primary[id] = true
		}
	}
	if len(primary) == 0 {
		out.Reason = "primary_pd_missing"
		return out
	}
	if len(primary) != 1 {
		out.Reason = "primary_pd_ambiguous"
		return out
	}
	if !in.PrimaryPDValid {
		out.Reason = "primary_pd_invalid"
		return out
	}
	for id := range primary {
		out.PD = id
	}
	tasks := append([]PDTaskEvidence(nil), in.Tasks...)
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	for _, task := range tasks {
		if task.SnapshotID == "" {
			out.Reason = "report_evidence_missing"
			return out
		}
		out.SnapshotIDs = append(out.SnapshotIDs, task.SnapshotID)
	}
	out.State = "eligible"
	out.Reason = ""
	return out
}
