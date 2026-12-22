// Package acceptanceschedule parses the single weekly occurrence supported by
// acceptance batches, whose identity remains one batch per Monday-based week.
package acceptanceschedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Weekly struct {
	Hour, Minute int
	Weekday      time.Weekday
}

// Parse accepts five-field weekly Cron or the legacy Friday HH:mm setting.
// Multiple occurrences are deliberately rejected: they cannot be represented by
// the existing one-batch-per-week identity.
func Parse(value string) (Weekly, error) {
	if clock, err := time.Parse("15:04", value); err == nil && clock.Format("15:04") == value {
		return Weekly{Hour: clock.Hour(), Minute: clock.Minute(), Weekday: time.Friday}, nil
	}
	invalid := fmt.Errorf("schedule must be weekly Cron 'minute hour * * weekday' (one fixed time, weekday 0-7 or SUN-SAT), or legacy HH:mm")
	fields := strings.Fields(value)
	if len(fields) != 5 || fields[2] != "*" || fields[3] != "*" {
		return Weekly{}, invalid
	}
	number := func(value string, max int) (int, bool) {
		if value == "" {
			return 0, false
		}
		for _, c := range value {
			if c < '0' || c > '9' {
				return 0, false
			}
		}
		n, err := strconv.Atoi(value)
		return n, err == nil && n >= 0 && n <= max
	}
	minute, ok := number(fields[0], 59)
	if !ok {
		return Weekly{}, invalid
	}
	hour, ok := number(fields[1], 23)
	if !ok {
		return Weekly{}, invalid
	}
	day, ok := number(fields[4], 7)
	if !ok {
		names := []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}
		for i, name := range names {
			if strings.EqualFold(fields[4], name) {
				day, ok = i, true
				break
			}
		}
	}
	if !ok {
		return Weekly{}, invalid
	}
	return Weekly{Hour: hour, Minute: minute, Weekday: time.Weekday(day % 7)}, nil
}
