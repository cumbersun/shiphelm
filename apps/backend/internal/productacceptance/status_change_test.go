package productacceptance

import (
	"errors"
	"testing"
)

func TestStatusChangeRequiresResultOnlyToComplete(t *testing.T) {
	passed, invalid := Passed, Result("invalid")
	for _, tc := range []struct {
		name, current, next string
		result              *Result
		blocked             bool
	}{
		{"start without result", "pending", "in_progress", nil, false},
		{"return to pending without result", "in_progress", "pending", nil, false},
		{"complete without result", "pending", "completed", nil, true},
		{"complete while processing without result", "in_progress", "completed", nil, true},
		{"complete with invalid result", "in_progress", "completed", &invalid, true},
		{"complete with result", "in_progress", "completed", &passed, false},
		{"unchanged completed legacy task", "completed", "completed", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateStatusChange(tc.current, tc.next, tc.result)
			if errors.Is(err, ErrInvalidState) != tc.blocked || (err != nil && !tc.blocked) {
				t.Fatalf("blocked=%v, got %v", tc.blocked, err)
			}
		})
	}
}
