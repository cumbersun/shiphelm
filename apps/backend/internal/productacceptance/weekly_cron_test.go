package productacceptance

import (
	"testing"
	"time"
)

func TestWeeklyCronSchedule(t *testing.T) {
	for _, tc := range []struct{ name, now, schedule, scope, want string }{
		{"Monday", "2026-11-06T09:00:00Z", "30 18 * * 1", "2026-11-02", "2026-11-09T10:30:00Z"},
		{"Sunday", "2026-11-06T09:00:00Z", "0 0 * * 0", "2026-11-02", "2026-11-07T16:00:00Z"},
		{"initial midnight inclusive", "2026-11-01T15:00:00Z", "0 0 * * 1", "2026-11-02", "2026-11-01T16:00:00Z"},
		{"next week after exact tick", "2026-11-01T16:00:00Z", "0 0 * * 1", "2026-11-02", "2026-11-08T16:00:00Z"},
		{"scope floor", "2026-10-01T00:00:00Z", "30 18 * * 1", "2026-11-02", "2026-11-02T10:30:00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now, _ := time.Parse(time.RFC3339, tc.now)
			got, err := NextScheduledInScope(now, tc.schedule, tc.scope)
			if err != nil || got.Format(time.RFC3339) != tc.want {
				t.Fatalf("got %v, %v; want %s", got, err, tc.want)
			}
		})
	}
}

func TestWeeklyCronController(t *testing.T) {
	var controller ScheduleController
	now := time.Date(2026, 11, 2, 10, 29, 0, 0, time.UTC)
	settings := ScheduleSettings{Enabled: true, Ready: true, Schedule: "30 18 * * 1", InitialWeekStart: "2026-11-02", Fingerprint: "cron"}
	plan, err := controller.Observe(now, settings)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.At.Equal(now.Add(time.Minute)) {
		t.Fatal(plan)
	}
	_, fire, err := controller.Fire(plan, plan.At.Add(30*time.Second), settings)
	if err != nil || !fire {
		t.Fatal(fire, err)
	}
	_, fire, err = controller.Fire(plan, plan.At.Add(40*time.Second), settings)
	if err != nil || fire {
		t.Fatal("duplicate timer fired", fire, err)
	}
	next, err := controller.Observe(plan.At, settings)
	if err != nil || !next.At.Equal(plan.At.AddDate(0, 0, 7)) {
		t.Fatal(next, err)
	}
	settings.Schedule = "0 0 * * 0"
	changed, err := controller.Observe(now, settings)
	if err != nil || changed.Revision == next.Revision {
		t.Fatal(changed, err)
	}
	_, fire, err = controller.Fire(next, next.At, settings)
	if err != nil || fire {
		t.Fatal("old timer fired", fire, err)
	}
}

func TestWeeklyCronAllWeekdays(t *testing.T) {
	now := time.Date(2026, 11, 1, 16, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ schedule, want string }{
		{"0 17 * * 1", "2026-11-02T09:00:00Z"},
		{"0 17 * * 2", "2026-11-03T09:00:00Z"},
		{"0 17 * * 3", "2026-11-04T09:00:00Z"},
		{"0 17 * * 4", "2026-11-05T09:00:00Z"},
		{"0 17 * * 5", "2026-11-06T09:00:00Z"},
		{"0 17 * * 6", "2026-11-07T09:00:00Z"},
		{"0 17 * * 0", "2026-11-08T09:00:00Z"},
		{"0 17 * * 7", "2026-11-08T09:00:00Z"},
	} {
		at, err := NextScheduledAt(now, tc.schedule)
		if err != nil || at.Format(time.RFC3339) != tc.want {
			t.Errorf("%s: %v %v", tc.schedule, at, err)
		}
	}
	for _, at := range []string{"2026-11-01T16:00:00Z", "2026-11-07T16:00:00Z", "2027-01-01T00:00:00Z"} {
		instant, _ := time.Parse(time.RFC3339, at)
		want := "2026-11-02"
		if at == "2027-01-01T00:00:00Z" {
			want = "2026-12-28"
		}
		if week := scheduleWeek(instant).Format("2006-01-02"); week != want {
			t.Errorf("%s week=%s want=%s", at, week, want)
		}
	}
}
