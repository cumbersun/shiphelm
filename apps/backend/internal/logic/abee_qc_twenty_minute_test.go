package logic

import (
	"context"
	"testing"
	"time"
)

func TestAbeeQCTwentyMinuteWindowKeepsTenMinuteBuffer(t *testing.T) {
	c := recurringDailyQCConfig()
	c.TodoDebugWindowStart = "2026-10-28T15:00:00+08:00"
	c.TodoDebugWindowEnd = "2026-10-28T15:40:00+08:00"
	c.TodoDebugCadenceStart = c.TodoDebugWindowStart
	c.TodoTaskDebugDispatchEnd = "2026-10-28T16:00:00+08:00"
	c.TodoDebugIntervalMinutes = 20
	c.TodoDebugBufferMinutes = 10
	campaign, err := buildAbeeTodoRollingCampaign("test", c, c.TodoDebugChatIDs)
	if err != nil {
		t.Fatal(err)
	}
	start, _ := time.Parse(time.RFC3339, c.TodoDebugWindowStart)
	if _, ok, _ := campaign.next(start, start.Add(19*time.Minute)); ok {
		t.Fatal("collected before 20-minute window closed")
	}
	for i := 0; i < 2; i++ {
		at := start.Add(time.Duration(i) * 20 * time.Minute)
		w, ok, e := campaign.next(at, at.Add(20*time.Minute))
		if e != nil || !ok || !w.WindowStart.Equal(at) || !w.WindowEnd.Equal(at.Add(20*time.Minute)) {
			t.Fatalf("wrong slot: %+v %v", w, e)
		}
	}
	if campaign.createDelay() != 10*time.Minute {
		t.Fatal("buffer changed")
	}
	c.TodoDebugBufferMinutes = 20
	if _, err := buildAbeeTodoRollingCampaign("test", c, c.TodoDebugChatIDs); err == nil {
		t.Fatal("window support must not expand buffer allowance")
	}
}

func TestAbeeQCTwentyMinuteTransitionPreservesOldTenMinuteSlots(t *testing.T) {
	c := recurringDailyQCConfig()
	c.TodoDebugWindowStart = "2026-10-28T14:00:00+08:00"
	c.TodoDebugCadenceStart = "2026-10-28T15:00:00+08:00"
	c.TodoDebugWindowEnd = "2026-10-28T15:40:00+08:00"
	c.TodoTaskDebugDispatchEnd = "2026-10-28T16:00:00+08:00"
	c.TodoDebugIntervalMinutes = 20
	c.TodoDebugBufferMinutes = 10
	c.TodoDebugPreviousIntervalMinutes = 10
	c.TodoDebugPreviousBufferMinutes = 10
	c.DailySummaryDebugWindowStart = c.TodoDebugWindowStart
	c.DailySummaryDebugWindowEnd = c.TodoDebugWindowEnd
	c.DailySummaryDebugIntervalMinutes = 20
	c.DailySummaryDebugWindowMinutes = 20
	c.DailySummaryDebugBufferMinutes = 10
	campaign, err := buildAbeeTodoRollingCampaign("test", c, c.TodoDebugChatIDs)
	if err != nil {
		t.Fatal(err)
	}
	cut, _ := time.Parse(time.RFC3339, c.TodoDebugCadenceStart)
	old, ok, err := campaign.next(cut.Add(-10*time.Minute), cut)
	if err != nil || !ok || !old.WindowEnd.Equal(cut) || campaign.slotSize(old.WindowStart) != 10*time.Minute {
		t.Fatalf("old window changed: %+v %v", old, err)
	}
	if _, _, _, err := validateAbeeDailyRecurringStatus("test", c); err != nil {
		t.Fatal(err)
	}
	p := &abeeDailySummaryProcessor{environment: "test", debugCampaignStart: cut.Add(-20 * time.Minute), debugCampaignEnd: cut.Add(40 * time.Minute), debugStopAt: cut.Add(time.Hour), debugInterval: 20 * time.Minute, debugWindow: 20 * time.Minute, debugCadenceStart: cut, debugPreviousInterval: 10 * time.Minute}
	var windows []AbeeDailyDebugRun
	if err := p.scheduleRecurringWindows(context.Background(), cut.Add(40*time.Minute), "qc-daily", "auto_requirement_chats", func(w AbeeDailyDebugRun) error { windows = append(windows, w); return nil }); err != nil {
		t.Fatal(err)
	}
	for _, w := range windows {
		want := 20 * time.Minute
		if w.WindowStart.Before(cut) {
			want = 10 * time.Minute
		}
		if w.WindowEnd.Sub(w.WindowStart) != want {
			t.Fatalf("changed historical daily window: %+v", w)
		}
	}
}
