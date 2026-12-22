package logic

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAbeeDailyRecurringReplayIsBoundedAndRetriesFailedEnqueue(t *testing.T) {
	start := time.Date(2026, 10, 28, 4, 30, 0, 0, abeeDailyZone)
	p := &abeeDailySummaryProcessor{environment: "test", debugCampaignStart: start, debugCampaignEnd: start.Add(time.Hour), debugStopAt: start.Add(2 * time.Hour)}
	calls := []time.Time{}
	fail := true
	enqueue := func(run AbeeDailyDebugRun) error {
		calls = append(calls, run.WindowStart)
		if fail {
			return errors.New("temporary inventory read failed")
		}
		return nil
	}
	if err := p.scheduleRecurringWindows(context.Background(), start.Add(45*time.Minute), "qc-daily", "auto_requirement_chats", enqueue); err == nil || !p.debugScheduleCursor.Equal(start) {
		t.Fatal("failed enqueue advanced durable-window cursor")
	}
	fail = false
	calls = nil
	if err := p.scheduleRecurringWindows(context.Background(), start.Add(45*time.Minute), "qc-daily", "auto_requirement_chats", enqueue); err != nil || len(calls) != 7 {
		t.Fatalf("unbounded catch-up %d %v", len(calls), err)
	}
	if err := p.scheduleRecurringWindows(context.Background(), start.Add(45*time.Minute), "qc-daily", "auto_requirement_chats", enqueue); err != nil || len(calls) != 11 {
		t.Fatalf("catch-up lost closed windows %d %v", len(calls), err)
	}
	if !calls[0].Equal(start.Add(40 * time.Minute)) {
		t.Fatal("newest closed window was not prioritized")
	}
	seen := map[time.Time]bool{}
	for _, at := range calls {
		seen[at] = true
	}
	for i := 0; i < 9; i++ {
		if !seen[start.Add(time.Duration(i)*5*time.Minute)] {
			t.Fatal("catch-up lost a historical window")
		}
	}
	if err := p.scheduleRecurringWindows(context.Background(), p.debugStopAt, "qc-daily", "auto_requirement_chats", enqueue); err != nil || len(calls) != 11 {
		t.Fatal("expired replay continued")
	}
}

func TestDailyRecurringOldEnqueueFailureDoesNotBlockLatest(t *testing.T) {
	start := time.Date(2026, 10, 28, 16, 0, 0, 0, abeeDailyZone)
	p := &abeeDailySummaryProcessor{environment: "test", debugCampaignStart: start, debugCampaignEnd: start.Add(48 * time.Hour), debugStopAt: start.Add(49 * time.Hour), debugCadenceStart: start, debugInterval: 10 * time.Minute}
	now := start.Add(25 * time.Minute)
	latest := start.Add(10 * time.Minute)
	seen := false
	err := p.scheduleRecurringWindows(context.Background(), now, "qc-daily", "auto_requirement_chats", func(r AbeeDailyDebugRun) error {
		if r.WindowStart.Equal(latest) {
			seen = true
			return nil
		}
		return errors.New("old window unavailable")
	})
	if err == nil || !seen || !p.debugScheduleCursor.Equal(start) {
		t.Fatalf("latest=%v cursor=%v err=%v", seen, p.debugScheduleCursor, err)
	}
}
