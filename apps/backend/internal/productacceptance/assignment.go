package productacceptance

import (
	"fmt"
	"sort"
	"time"
)

// Reviewer must come from the repository's active, in-scope, selected-business
// effective PD Owner query. Unfinished includes locked reservations not yet
// represented by a Mission, across businesses and reviewer roles.
type Reviewer struct {
	ID           string
	Unfinished   int
	LastAssigned *time.Time
}
type Assignment struct {
	Skipped    bool `json:",omitempty"`
	ReviewerID string
	PendingPMO bool
	Reason     string
}

// AssignOwner decides under the caller's allocation transaction lock. Persist
// this decision and reserve its load before assigning another task; retries
// must read the locked decision rather than call this function again.
func AssignOwner(executionPD string, owners []Reviewer) (Assignment, error) {
	if executionPD == "" {
		return Assignment{}, fmt.Errorf("execution PD is required")
	}
	valid := make([]Reviewer, 0, len(owners))
	seen := map[string]bool{}
	for _, owner := range owners {
		if owner.ID == "" || owner.Unfinished < 0 || seen[owner.ID] {
			return Assignment{}, fmt.Errorf("invalid or duplicate Owner %q", owner.ID)
		}
		seen[owner.ID] = true
		if owner.ID != executionPD {
			valid = append(valid, owner)
		}
	}
	if len(valid) == 0 {
		return Assignment{}, fmt.Errorf("no_non_self_owner: 没有可用的非本人 Owner，无法创建复检任务")
	}
	sort.Slice(valid, func(i, j int) bool {
		a, b := valid[i], valid[j]
		if a.Unfinished != b.Unfinished {
			return a.Unfinished < b.Unfinished
		}
		if (a.LastAssigned == nil) != (b.LastAssigned == nil) {
			return a.LastAssigned == nil
		}
		if a.LastAssigned != nil && !a.LastAssigned.Equal(*b.LastAssigned) {
			return a.LastAssigned.Before(*b.LastAssigned)
		}
		return a.ID < b.ID
	})
	return Assignment{ReviewerID: valid[0].ID}, nil
}

// AssignLeader skips an unconfigured Leader. Self-review still goes to the
// requirement PMO for explicit assignment before the review can be completed.
func AssignLeader(executionPD, leader, pmo string) (Assignment, error) {
	if executionPD == "" {
		return Assignment{}, fmt.Errorf("execution PD is required")
	}
	if leader == "" {
		return Assignment{Skipped: true, Reason: "leader_mapping_missing"}, nil
	}
	if leader == executionPD {
		return pmoFallback(pmo, "leader_is_execution_pd")
	}
	return Assignment{ReviewerID: leader}, nil
}
func pmoFallback(pmo, reason string) (Assignment, error) {
	if pmo == "" {
		return Assignment{}, fmt.Errorf("designated PMO is required for %s", reason)
	}
	return Assignment{ReviewerID: pmo, PendingPMO: true, Reason: reason}, nil
}
