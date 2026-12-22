package logic

import (
	"context"
	"fmt"
	"strings"
	"time"
)

var abeeDailyZone = time.FixedZone("UTC+08:00", 8*60*60)

// PreviousAbeeDailyWindow 返回东八区上一个完整自然日的 [start, end) 窗口。
// 周末和节假日也照常返回窗口；是否发总结由完整采集后的业务结果决定。
func PreviousAbeeDailyWindow(now time.Time) (start, end time.Time) {
	local := now.In(abeeDailyZone)
	end = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, abeeDailyZone)
	start = end.AddDate(0, 0, -1)
	return start, end
}

// AbeeDailyEnqueueDue reports whether a new automatic daily run may be enqueued.
// The enqueue window is [06:00, 08:00) UTC+08:00; already queued/retryable jobs
// remain processable outside this window.
func AbeeDailyEnqueueDue(now time.Time) bool {
	local := now.In(abeeDailyZone)
	start := time.Date(local.Year(), local.Month(), local.Day(), 6, 0, 0, 0, abeeDailyZone)
	end := start.Add(2 * time.Hour)
	return !local.Before(start) && local.Before(end)
}

func abeeDailyDeliveryTime(windowEnd time.Time, clock string) (time.Time, error) {
	if windowEnd.IsZero() || len(clock) != 5 {
		return time.Time{}, fmt.Errorf("Abee daily delivery time must be HH:MM")
	}
	parsed, err := time.Parse("15:04", clock)
	if err != nil || parsed.Format("15:04") != clock {
		return time.Time{}, fmt.Errorf("Abee daily delivery time must be HH:MM")
	}
	day := windowEnd.In(abeeDailyZone)
	return time.Date(day.Year(), day.Month(), day.Day(), parsed.Hour(), parsed.Minute(), 0, 0, abeeDailyZone), nil
}

// AbeeDebugWindow freezes one explicitly short test replay window. Callers must
// still use run_kind=debug and a unique debug_run_id when persisting the job.
func AbeeDebugWindow(now time.Time, duration time.Duration) (start, end time.Time, err error) {
	if now.IsZero() || (duration != 10*time.Minute && duration != time.Hour) {
		return time.Time{}, time.Time{}, fmt.Errorf("Abee debug window must be 10 minutes or 1 hour")
	}
	end = now.In(abeeDailyZone)
	return end.Add(-duration), end, nil
}

type abeeDailyJobEnqueuer interface {
	EnqueueEligibleDailyChats(context.Context, string, string, time.Time, time.Time, time.Time) (int64, error)
}

// ScheduleAbeeDailySummaryJobs materializes one frozen job per currently eligible
// requirement chat during the daily enqueue window. Repository uniqueness makes
// repeated scheduler ticks safe; this function does not claim or process retries.
func ScheduleAbeeDailySummaryJobs(ctx context.Context, jobs abeeDailyJobEnqueuer, environment, appID string, now time.Time) (int64, error) {
	if !AbeeDailyEnqueueDue(now) {
		return 0, nil
	}
	if jobs == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return 0, fmt.Errorf("Abee daily summary scheduler requires repository, environment, and app id")
	}
	start, end := PreviousAbeeDailyWindow(now)
	return jobs.EnqueueEligibleDailyChats(ctx, environment, appID, start, start, end)
}
