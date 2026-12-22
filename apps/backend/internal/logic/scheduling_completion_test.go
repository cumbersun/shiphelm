package logic

import "testing"

func TestSchedulingEligibility(t *testing.T) {
	for _, c := range []struct {
		dev, qc, schedule string
		want              bool
	}{
		{"done", "done", "pending", true}, {"completed", "done", "active", true},
		{"done", "active", "pending", false}, {"skipped", "done", "pending", false},
		{"done", "done", "skipped", false}, {"done", "done", "done", false}, {"done", "done", "terminated", false},
	} {
		if got := schedulingEligible(c.dev, c.qc, c.schedule); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
