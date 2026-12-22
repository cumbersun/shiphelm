package logic

import "testing"

func TestWorkflowUploadTarget(t *testing.T) {
	for _, c := range []struct {
		target, last string
		ok           bool
	}{{"", "", true}, {"doc", "doc", true}, {"doc", "", false}, {"other", "doc", false}} {
		if (validateLocalArtifactUpdate(c.target, c.last) == nil) != c.ok {
			t.Fatalf("target %q last %q", c.target, c.last)
		}
	}
}
