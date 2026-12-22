package logic

import (
	"testing"
	"time"
)

func TestAbeeTodoRollingQueueRejoinSkipsPreJoinButRetainsFirstPartialSlot(t *testing.T) {
	c, err := buildAbeeTodoRollingCampaign("test", rollingQCConfig(), []string{"oc_one", "oc_two"})
	if err != nil {
		t.Fatal(err)
	}
	baseline := c.start.Add(7*time.Minute + 31*time.Second)
	q := newAbeeTodoRollingQueue(nil, baseline)
	if _, ready, err := q.next(c, c.start.Add(9*time.Minute)); err != nil || ready {
		t.Fatal("pre-join slots became eligible", err)
	}
	run, ready, err := q.next(c, c.start.Add(11*time.Minute))
	if err != nil || !ready || !run.WindowStart.Equal(c.start.Add(5*time.Minute)) || !run.WindowEnd.Equal(c.start.Add(10*time.Minute)) {
		t.Fatalf("first partial slot lost: %+v %t %v", run, ready, err)
	}
	q.finish(run.WindowStart, true, c.start.Add(11*time.Minute))
	if _, ready, err = q.next(c, c.start.Add(11*time.Minute)); err != nil || ready {
		t.Fatal("pre-join backlog or completed partial slot replayed", err)
	}
	// Repository restores the canonical enclosing slot from the exact sealed
	// post-join interval, so a new process does not infer that interval again.
	q = newAbeeTodoRollingQueue([]time.Time{c.start.Add(5 * time.Minute)}, baseline)
	run, ready, err = q.next(c, c.start.Add(17*time.Minute))
	if err != nil || !ready || !run.WindowStart.Equal(c.start.Add(10*time.Minute)) {
		t.Fatalf("restart lost next new window: %+v %v", run, err)
	}
	q = newAbeeTodoRollingQueue(nil, c.start.Add(10*time.Minute))
	if _, ready, err = q.next(c, c.start.Add(11*time.Minute)); err != nil || ready {
		t.Fatal("join exactly at boundary included previous window", err)
	}
}
