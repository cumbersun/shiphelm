package dispatcher

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/event-consumer/internal/model"
)

func TestIntervalLimiterReservesBackfillSlots(t *testing.T) {
	now := time.Date(2026, 8, 25, 8, 0, 0, 0, time.UTC)
	limiter := newIntervalLimiter(time.Second)
	limiter.now = func() time.Time { return now }

	if delay := limiter.reserve(); delay != 0 {
		t.Fatalf("first delay = %s, want 0", delay)
	}
	if delay := limiter.reserve(); delay != time.Second {
		t.Fatalf("second delay = %s, want 1s", delay)
	}
	if delay := limiter.reserve(); delay != 2*time.Second {
		t.Fatalf("third delay = %s, want 2s", delay)
	}
}

func TestIntervalLimiterStopsOnCancellation(t *testing.T) {
	limiter := newIntervalLimiter(time.Hour)
	if err := limiter.Wait(context.Background()); err != nil {
		t.Fatalf("first Wait() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := limiter.Wait(ctx); err != context.Canceled {
		t.Fatalf("cancelled Wait() error = %v, want context.Canceled", err)
	}
}

func TestHTTPErrorIncludesResponseBody(t *testing.T) {
	err := (&httpError{statusCode: 500, body: `{"error":"invalid payload"}`}).Error()
	want := `http status 500: {"error":"invalid payload"}`
	if err != want {
		t.Fatalf("Error() = %q, want %q", err, want)
	}
}

func TestWebhookLatencyMetricsCalculatesPercentiles(t *testing.T) {
	metrics := webhookLatencyMetrics{windowStart: time.Date(2026, 8, 25, 8, 0, 0, 0, time.UTC)}
	for i := 1; i <= 100; i++ {
		metrics.record(time.Duration(i)*time.Millisecond, true)
	}
	snapshot, ok := metrics.snapshotIfDue(time.Date(2026, 8, 25, 8, 1, 0, 0, time.UTC), time.Minute)
	if !ok {
		t.Fatal("expected a completed metrics window")
	}
	min, avg, p50, p95, p99, max := snapshot.summary()
	if min != time.Millisecond || avg != 50*time.Millisecond+500*time.Microsecond || p50 != 50*time.Millisecond || p95 != 95*time.Millisecond || p99 != 99*time.Millisecond || max != 100*time.Millisecond {
		t.Fatalf("summary min=%s avg=%s p50=%s p95=%s p99=%s max=%s", min, avg, p50, p95, p99, max)
	}
	if snapshot.Requests != 100 || snapshot.Successes != 100 || snapshot.Failures != 0 {
		t.Fatalf("counts=%+v", snapshot)
	}
}

func TestGroupEventsKeepsParentAndChildrenInCausalOrder(t *testing.T) {
	requestOne := int64(101)
	requestTwo := int64(102)
	events := []model.NexusOutbox{
		{ID: 1, EventType: "bug.created", AggregateType: "bug", AggregateID: "bug-1", RequestEventID: &requestOne},
		{ID: 2, EventType: "work_item.created", AggregateType: "work_item", AggregateID: "work-1", RequestEventID: &requestOne},
		{ID: 3, EventType: "work_item.updated", AggregateType: "work_item", AggregateID: "work-1", RequestEventID: &requestTwo},
		{ID: 4, EventType: "bug.created", AggregateType: "bug", AggregateID: "bug-2"},
	}

	groups := groupEventsByAggregate(events)
	if len(groups) != 2 {
		t.Fatalf("group count = %d, want 2", len(groups))
	}
	if len(groups[0]) != 3 {
		t.Fatalf("causal group size = %d, want 3", len(groups[0]))
	}
	for index, wantID := range []int64{1, 2, 3} {
		if groups[0][index].ID != wantID {
			t.Fatalf("causal group[%d].ID = %d, want %d", index, groups[0][index].ID, wantID)
		}
	}
	if len(groups[1]) != 1 || groups[1][0].ID != 4 {
		t.Fatalf("unrelated group = %#v, want event 4", groups[1])
	}
}
