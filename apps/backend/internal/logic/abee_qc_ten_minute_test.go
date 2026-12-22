package logic

import (
	"context"
	"testing"
	"time"
)

func TestAbeeQCTenMinuteCadenceKeepsOldWindowsAndReviewBuffer(t *testing.T) {
	c := recurringDailyQCConfig()
	c.TodoDebugIntervalMinutes = 10
	c.TodoDebugBufferMinutes = 10
	c.TodoDebugCadenceStart = "2026-10-28T15:20:00+08:00"
	c.DailySummaryDebugIntervalMinutes = 10
	c.DailySummaryDebugWindowMinutes = 10
	c.DailySummaryDebugBufferMinutes = 10
	campaign, err := buildAbeeTodoRollingCampaign("test", c, c.TodoDebugChatIDs)
	if err != nil {
		t.Fatal(err)
	}
	cutover, _ := time.Parse(time.RFC3339, c.TodoDebugCadenceStart)
	old, ok, err := campaign.next(cutover.Add(-5*time.Minute), cutover)
	if err != nil || !ok || !old.WindowEnd.Equal(cutover) {
		t.Fatalf("old frozen window changed: %+v %v", old, err)
	}
	w, ok, err := campaign.next(cutover, cutover.Add(10*time.Minute))
	if err != nil || !ok || w.WindowEnd.Sub(w.WindowStart) != 10*time.Minute {
		t.Fatalf("10m collection unavailable: %+v %v", w, err)
	}
	in, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), abeeTodoDebugSnapshotFake{ids: c.TodoDebugChatIDs, fresh: true}, "test", "app", c, cutover.Add(15*time.Minute))
	if err != nil || in.DebugCreateDelay != 10*time.Minute {
		t.Fatalf("dispatch buffer: %+v %v", in, err)
	}
	if _, _, _, err = validateAbeeDailyRecurringStatus("test", c); err != nil {
		t.Fatal(err)
	}
	p := &abeeDailySummaryProcessor{environment: "test", debugCampaignStart: cutover.Add(-5 * time.Minute), debugCampaignEnd: cutover.Add(time.Hour), debugStopAt: cutover.Add(2 * time.Hour), debugInterval: 10 * time.Minute, debugWindow: 10 * time.Minute, debugCadenceStart: cutover}
	var windows []AbeeDailyDebugRun
	err = p.scheduleRecurringWindows(context.Background(), cutover.Add(21*time.Minute), "qc-daily", "auto_requirement_chats", func(w AbeeDailyDebugRun) error { windows = append(windows, w); return nil })
	// Scheduler first prioritizes the newest window, then idempotently fills history.
	if err != nil || len(windows) != 4 || !windows[0].WindowStart.Equal(cutover.Add(10*time.Minute)) ||
		windows[1].WindowEnd.Sub(windows[1].WindowStart) != 5*time.Minute ||
		windows[2].WindowEnd.Sub(windows[2].WindowStart) != 10*time.Minute || !windows[2].WindowStart.Equal(cutover) ||
		windows[3].RunID != windows[0].RunID {
		t.Fatalf("mixed cadence replay: %+v %v", windows, err)
	}
}
