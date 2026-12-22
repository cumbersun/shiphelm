package logic

import (
	"context"
	"testing"
	"time"
)

type dailyJobEnqueuerSpy struct {
	calls int
	env   string
	appID string
	date  time.Time
	start time.Time
	end   time.Time
	count int64
	err   error
}

func (s *dailyJobEnqueuerSpy) EnqueueEligibleDailyChats(_ context.Context, env, appID string, date, start, end time.Time) (int64, error) {
	s.calls++
	s.env, s.appID, s.date, s.start, s.end = env, appID, date, start, end
	return s.count, s.err
}

func TestPreviousAbeeDailyWindowUsesFixedUTCPlusEight(t *testing.T) {
	for _, now := range []time.Time{
		time.Date(2026, 9, 29, 0, 1, 0, 0, time.FixedZone("UTC+08", 8*3600)),
		time.Date(2026, 9, 28, 16, 1, 0, 0, time.UTC),
	} {
		start, end := PreviousAbeeDailyWindow(now)
		if start.Unix() != 1790524800 || end.Unix() != 1790611200 {
			t.Fatalf("window for %v = %v..%v", now, start, end)
		}
	}
}

func TestPreviousAbeeDailyWindowDoesNotSkipWeekend(t *testing.T) {
	start, end := PreviousAbeeDailyWindow(time.Date(2026, 9, 27, 8, 0, 0, 0, time.FixedZone("UTC+08", 8*3600)))
	if start.Weekday() != time.Saturday || end.Weekday() != time.Sunday || end.Sub(start) != 24*time.Hour {
		t.Fatalf("weekend window = %v..%v", start, end)
	}
}

func TestAbeeDailyEnqueueWindowIsSixToEightUTCPlusEight(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"before", time.Date(2026, 9, 29, 5, 59, 59, 0, time.FixedZone("UTC+08", 8*3600)), false},
		{"start inclusive", time.Date(2026, 9, 29, 6, 0, 0, 0, time.FixedZone("UTC+08", 8*3600)), true},
		{"inside", time.Date(2026, 9, 29, 7, 59, 59, 0, time.FixedZone("UTC+08", 8*3600)), true},
		{"end exclusive", time.Date(2026, 9, 29, 8, 0, 0, 0, time.FixedZone("UTC+08", 8*3600)), false},
		{"UTC input", time.Date(2026, 9, 28, 22, 30, 0, 0, time.UTC), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AbeeDailyEnqueueDue(tt.now); got != tt.want {
				t.Fatalf("AbeeDailyEnqueueDue(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}

func TestAbeeDailyEnqueueWindowDoesNotSkipWeekend(t *testing.T) {
	if !AbeeDailyEnqueueDue(time.Date(2026, 9, 27, 6, 0, 0, 0, abeeDailyZone)) {
		t.Fatal("daily enqueue must run on Sunday")
	}
}

func TestScheduleAbeeDailySummaryJobsOnlyEnqueuesInWindow(t *testing.T) {
	ctx := context.Background()
	dueAt := time.Date(2026, 9, 29, 6, 30, 0, 0, time.FixedZone("UTC+08", 8*3600))

	spy := &dailyJobEnqueuerSpy{count: 3}
	count, err := ScheduleAbeeDailySummaryJobs(ctx, spy, "test", "app-1", dueAt)
	if err != nil || count != 3 {
		t.Fatalf("due schedule = (%d, %v), want (3, nil)", count, err)
	}
	if spy.calls != 1 || spy.env != "test" || spy.appID != "app-1" {
		t.Fatalf("enqueuer call = %+v", spy)
	}
	if spy.date.Format("2006-01-02") != "2026-09-28" || !spy.start.Equal(time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)) || !spy.end.Equal(time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)) {
		t.Fatalf("frozen daily window = date %v, %v..%v", spy.date, spy.start, spy.end)
	}

	spy = &dailyJobEnqueuerSpy{}
	count, err = ScheduleAbeeDailySummaryJobs(ctx, spy, "test", "app-1", dueAt.Add(2*time.Hour))
	if err != nil || count != 0 || spy.calls != 0 {
		t.Fatalf("after-window schedule = (%d, %v), calls=%d; want no-op", count, err, spy.calls)
	}
}

func TestAbeeDebugWindowAllowsOnlyTenMinutesOrOneHour(t *testing.T) {
	now := time.Date(2026, 9, 30, 7, 15, 0, 0, time.FixedZone("UTC+08", 8*3600))
	for _, duration := range []time.Duration{10 * time.Minute, time.Hour} {
		start, end, err := AbeeDebugWindow(now, duration)
		if err != nil || !end.Equal(now) || !start.Equal(now.Add(-duration)) {
			t.Fatalf("AbeeDebugWindow(%v) = %v..%v, %v", duration, start, end, err)
		}
	}
	for _, duration := range []time.Duration{0, time.Minute, 24 * time.Hour} {
		if _, _, err := AbeeDebugWindow(now, duration); err == nil {
			t.Fatalf("AbeeDebugWindow(%v) should reject unsupported duration", duration)
		}
	}
}

func TestAbeeDailyDeliveryTimeUsesFollowingDayAtEightThirty(t *testing.T) {
	windowEnd := time.Date(2026, 10, 20, 0, 0, 0, 0, abeeDailyZone)
	due, err := abeeDailyDeliveryTime(windowEnd, "08:30")
	if err != nil || !due.Equal(time.Date(2026, 10, 20, 8, 30, 0, 0, abeeDailyZone)) {
		t.Fatalf("delivery due = %v, %v", due, err)
	}
	for _, value := range []string{"8:30", "24:00", "08:30:00"} {
		if _, err := abeeDailyDeliveryTime(windowEnd, value); err == nil {
			t.Fatalf("invalid delivery time %q accepted", value)
		}
	}
}
