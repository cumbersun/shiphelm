package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

func nimbusStatusRank(status string) int {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case types.NimbusStatusSubmitted:
		return 1
	case types.NimbusStatusApproved:
		return 2
	case types.NimbusStatusPublished, types.NimbusStatusFailed, types.NimbusStatusCancelled:
		return 3
	default:
		return 0
	}
}

func nimbusStatusTerminal(status string) bool {
	return nimbusStatusRank(status) == 3
}

// NimbusTaskTransition maps a validated Nimbus status to the existing Codrive
// work-item state machine. APPROVED, FAILED and CANCELLED leave the task
// state untouched; their business meaning is represented by the activity.
func NimbusTaskTransition(current, remote string) (next string, changed bool, err error) {
	current = strings.ToLower(strings.TrimSpace(current))
	remote = strings.ToUpper(strings.TrimSpace(remote))
	if current == "" {
		current = "pending"
	}
	switch remote {
	case types.NimbusStatusSubmitted:
		if current == "pending" {
			return "in_progress", true, nil
		}
		return current, false, nil
	case types.NimbusStatusPublished:
		if current == "pending" || current == "in_progress" {
			return "completed", true, nil
		}
		return current, false, nil
	case types.NimbusStatusApproved, types.NimbusStatusFailed, types.NimbusStatusCancelled:
		return current, false, nil
	default:
		return current, false, fmt.Errorf("unsupported Nimbus status %q", remote)
	}
}

// NimbusReleaseStatusTransition applies the release-order state machine. A
// terminal order is immutable; a new deployment must use another ticket number.
func NimbusReleaseStatusTransition(current, remote string) (next string, changed, duplicate bool, err error) {
	current = strings.ToUpper(strings.TrimSpace(current))
	remote = strings.ToUpper(strings.TrimSpace(remote))
	if nimbusStatusRank(remote) == 0 {
		return current, false, false, fmt.Errorf("unsupported Nimbus status %q", remote)
	}
	if current == "" {
		return remote, true, false, nil
	}
	if current == remote {
		return current, false, true, nil
	}
	if nimbusStatusTerminal(current) {
		return current, false, false, fmt.Errorf("terminal Nimbus status %q cannot transition to %q", current, remote)
	}
	if nimbusStatusRank(remote) < nimbusStatusRank(current) {
		return current, false, false, fmt.Errorf("Nimbus status %q cannot move backward to %q", current, remote)
	}
	return remote, true, false, nil
}
