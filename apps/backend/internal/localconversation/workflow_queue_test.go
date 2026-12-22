package localconversation

import "testing"

func TestArchivedWorkflowQueueStillDispatches(t *testing.T) {
	step := "step"
	for _, tc := range []struct {
		c    Conversation
		want bool
	}{
		{Conversation{Status: "active"}, true},
		{Conversation{Status: "archived"}, false},
		{Conversation{Status: "archived", WorkflowStepID: &step}, true},
		{Conversation{Status: "archived", WorkflowStepID: &step, QueuePaused: true}, false},
	} {
		if CanDispatchConversation(tc.c) != tc.want {
			t.Errorf("%+v", tc)
		}
	}
}
