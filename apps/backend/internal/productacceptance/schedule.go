package productacceptance

import (
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/iteration"
	"gateai_aicp/apps/backend/internal/pkg/acceptanceschedule"
)

func shanghai() *time.Location {
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		panic("product acceptance review requires Asia/Shanghai timezone data: " + err.Error())
	}
	return zone
}

// NextScheduledAt returns only a future scheduled instant. Restoring an established
// batch is a separate operation and must use its persisted scheduled_at.
func NextScheduledAt(now time.Time, schedule string) (time.Time, error) {
	parsed, err := acceptanceschedule.Parse(schedule)
	if err != nil {
		return time.Time{}, err
	}
	zone := shanghai()
	local := now.In(zone)
	delta := (int(parsed.Weekday) - int(local.Weekday()) + 7) % 7
	next := time.Date(local.Year(), local.Month(), local.Day(), parsed.Hour, parsed.Minute, 0, 0, zone).AddDate(0, 0, delta)
	if !next.After(now) {
		next = next.AddDate(0, 0, 7)
	}
	return next.UTC(), nil
}

// ReviewDates returns UTC timestamps for Shanghai start-of-creation-day and
// the exclusive end of the specified subsequent Monday-Friday workday. Day zero
// is the creation day. Holidays and adjusted weekends do not change this rule.
func ReviewDates(created time.Time, workingDays int) (start, exclusiveDue time.Time) {
	local := created.In(shanghai())
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	start = day.UTC()
	carrier := iteration.AddWorkingDays(day, workingDays)
	day = time.Date(carrier.Year(), carrier.Month(), carrier.Day(), 0, 0, 0, 0, local.Location())
	return start, day.AddDate(0, 0, 1).UTC()
}

// NextScheduledInScope also excludes weeks before the explicitly configured first
// deployment week. Empty scope preserves the pure legacy scheduling helper.
func NextScheduledInScope(now time.Time, schedule, initialWeekStart string) (time.Time, error) {
	next, err := NextScheduledAt(now, schedule)
	if err != nil || initialWeekStart == "" {
		return next, err
	}
	initial, err := time.ParseInLocation("2006-01-02", initialWeekStart, shanghai())
	if err != nil || initial.Weekday() != time.Monday || initial.Format("2006-01-02") != initialWeekStart {
		return time.Time{}, fmt.Errorf("initial scope must be a Monday")
	}
	first, err := NextScheduledAt(initial.Add(-time.Nanosecond), schedule)
	if err != nil {
		return time.Time{}, err
	}
	if next.Before(first) {
		return first, nil
	}
	return next, nil
}

// NextFriday is retained for callers using the legacy helper name.
func NextFriday(now time.Time, schedule string) (time.Time, error) {
	return NextScheduledAt(now, schedule)
}

// NextFridayInScope is retained for callers using the legacy helper name.
func NextFridayInScope(now time.Time, schedule, scope string) (time.Time, error) {
	return NextScheduledInScope(now, schedule, scope)
}
