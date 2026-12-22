package workflowexecution

import "testing"

func TestConversationOperationPolicy(t *testing.T) {
	for _, tc := range []struct {
		op                       string
		multiple, existing, want bool
	}{
		{"ensure", false, true, true}, {"create", false, true, false}, {"create", true, true, true},
		{"restart", false, true, true}, {"restore", false, true, false}, {"restore", false, false, true},
		{"restore", true, true, true}, {"invalid", true, false, false},
	} {
		if err := CheckConversationOperation(tc.op, tc.multiple, tc.existing); (err == nil) != tc.want {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}
