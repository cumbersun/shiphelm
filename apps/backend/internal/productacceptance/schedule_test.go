package productacceptance

import (
	"testing"
	"time"
)

func TestNextFridayNeverCatchesUp(t *testing.T) {
	zone, _ := time.LoadLocation("Asia/Shanghai")
	for _, tt := range []struct{ now, want string }{{"2026-11-05 10:00", "2026-11-06 17:00"}, {"2026-11-06 16:59", "2026-11-06 17:00"}, {"2026-11-06 17:00", "2026-11-13 17:00"}, {"2026-11-06 17:01", "2026-11-13 17:00"}, {"2026-11-07 00:00", "2026-11-13 17:00"}} {
		now, _ := time.ParseInLocation("2006-01-02 15:04", tt.now, zone)
		next, err := NextFriday(now.UTC(), "17:00")
		if err != nil {
			t.Fatal(err)
		}
		if next.In(zone).Format("2006-01-02 15:04") != tt.want {
			t.Fatalf("%s => %s want %s", tt.now, next, tt.want)
		}
	}
	if _, err := NextFriday(time.Now(), "7:00"); err == nil {
		t.Fatal("accepted noncanonical time")
	}
}
func TestReviewDatesUseShanghaiCreationDay(t *testing.T) {
	created := time.Date(2026, 11, 5, 17, 0, 0, 0, time.UTC) // Friday 01:00 Shanghai
	start, exclusiveDue := ReviewDates(created, 5)
	zone, _ := time.LoadLocation("Asia/Shanghai")
	if start.In(zone).Format("2006-01-02 15:04") != "2026-11-06 00:00" {
		t.Fatal(start)
	}
	if exclusiveDue.In(zone).Format("2006-01-02 15:04") != "2026-11-14 00:00" {
		t.Fatal(exclusiveDue)
	}
}

// Explicit calendar examples cover the policy's day-zero and weekday-only rule.
// Expected dates are fixed acceptance examples, not computed by AddWorkingDays.
func TestReviewDatesWeekdayPolicyBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, created, start, exclusiveDue string
	}{
		{"Friday UTC previous day", "2026-11-05T16:30:00Z", "2026-11-06", "2026-11-14"},
		{"Saturday creation", "2026-11-07T12:00:00+08:00", "2026-11-07", "2026-11-14"},
		{"Sunday creation", "2026-11-08T23:59:59+08:00", "2026-11-08", "2026-11-14"},
		{"weekday counts across year", "2026-12-25T10:00:00+08:00", "2026-12-25", "2027-01-02"},
		{"weekend excluded across year", "2026-12-26T10:00:00+08:00", "2026-12-26", "2027-01-02"},
		{"year end creation day zero", "2026-12-31T23:59:59+08:00", "2026-12-31", "2027-01-08"},
		{"leap February", "2024-02-28T10:00:00+08:00", "2024-02-28", "2024-03-07"},
		{"nonleap February", "2025-02-28T10:00:00+08:00", "2025-02-28", "2025-03-08"},
		{"weekdays across month", "2026-04-30T10:00:00+08:00", "2026-04-30", "2026-05-08"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			created, err := time.Parse(time.RFC3339, tc.created)
			if err != nil {
				t.Fatal(err)
			}
			wantStart, err := time.ParseInLocation("2006-01-02", tc.start, shanghai())
			if err != nil {
				t.Fatal(err)
			}
			wantDue, err := time.ParseInLocation("2006-01-02", tc.exclusiveDue, shanghai())
			if err != nil {
				t.Fatal(err)
			}
			// An equivalent instant with another offset must not alter Shanghai dates.
			for _, instant := range []time.Time{created, created.In(time.FixedZone("other", -10*60*60))} {
				start, due := ReviewDates(instant, 5)
				if !start.Equal(wantStart) || !due.Equal(wantDue) || start.Location() != time.UTC || due.Location() != time.UTC {
					t.Fatalf("got %s / %s want %s / %s UTC instants", start, due, wantStart, wantDue)
				}
			}
		})
	}
}

func TestReviewDatesMandatoryThreeWorkdays(t *testing.T) {
	for _, tc := range []struct{ created, exclusiveDue string }{
		{"2026-11-06T17:00:00+08:00", "2026-11-12"},
		{"2026-11-07T12:00:00+08:00", "2026-11-12"},
		{"2026-11-08T23:59:59+08:00", "2026-11-12"},
		{"2026-12-31T23:59:59+08:00", "2027-01-06"},
		{"2024-02-28T10:00:00+08:00", "2024-03-05"},
	} {
		t.Run(tc.created, func(t *testing.T) {
			created, err := time.Parse(time.RFC3339, tc.created)
			if err != nil {
				t.Fatal(err)
			}
			start, due := ReviewDates(created, 3)
			if start.In(shanghai()).Format("2006-01-02") != created.In(shanghai()).Format("2006-01-02") || due.In(shanghai()).Format("2006-01-02 15:04") != tc.exclusiveDue+" 00:00" {
				t.Fatalf("unexpected three-workday schedule: %s / %s", start, due)
			}
		})
	}
}
