package taskengineconsumer

import (
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
)

func TestHeaderValueMatchesTraceparentCaseInsensitively(t *testing.T) {
	t.Parallel()
	headers := []messagequeue.Header{{Key: "TraceParent", Value: []byte("00-trace-span-01")}}
	if got := HeaderValue(headers, "traceparent"); got != "00-trace-span-01" {
		t.Fatalf("header = %q", got)
	}
}

func TestDailyScanSchedulerUsesConfiguredTimezoneAndTime(t *testing.T) {
	t.Parallel()
	dailyRuns := 0
	recoveryRuns := 0
	scheduler, err := newDailyScanScheduler(config.TaskEngineScheduleConfig{
		Timezone: "Asia/Shanghai",
		Hour:     8,
		Minute:   30,
	}, func() { dailyRuns++ }, func() { recoveryRuns++ })
	if err != nil {
		t.Fatal(err)
	}
	entries := scheduler.Entries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want daily trigger and recovery trigger", len(entries))
	}
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	before := time.Date(2026, 9, 12, 8, 29, 59, 0, location)
	if got, want := entries[0].Schedule.Next(before), time.Date(2026, 9, 12, 8, 30, 0, 0, location); !got.Equal(want) {
		t.Fatalf("next daily run = %s, want %s", got, want)
	}
	if got := entries[1].Schedule.Next(before); got.Sub(before) != time.Minute {
		t.Fatalf("next recovery run = %s, want one minute after %s", got, before)
	}
	entries[0].Job.Run()
	entries[1].Job.Run()
	if dailyRuns != 1 || recoveryRuns != 1 {
		t.Fatalf("callbacks daily=%d recovery=%d, want one each", dailyRuns, recoveryRuns)
	}
}
