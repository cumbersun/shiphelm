package workflowexecution

import "testing"

func TestArtifactToolRetryBudget(t *testing.T) {
	state := ArtifactToolState{}
	for n := 0; n < 3; n++ {
		if !state.CanAttempt("file") {
			t.Fatalf("attempt %d rejected", n)
		}
		state.Fail("file")
	}
	if state.CanAttempt("file") {
		t.Fatal("unbounded retries")
	}
	if !state.CanAttempt("other") {
		t.Fatal("sibling blocked")
	}
}
