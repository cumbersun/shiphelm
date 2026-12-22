package logic

import (
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestAbeeTodoFormalBaselineStartsAfterObservedJoin(t *testing.T) {
	joined := time.Date(2026, 10, 20, 9, 3, 12, 345000000, abeeDailyZone)
	status := repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 2, JoinedAt: joined}
	baseline, err := AbeeTodoFormalBaseline(status, joined.Add(time.Minute))
	if err != nil || !baseline.Equal(joined.Add(655*time.Millisecond)) {
		t.Fatalf("baseline=%s err=%v", baseline, err)
	}
	start, end, ready, err := NextAbeeTodoFormalWindow(baseline, joined.Add(3*time.Hour))
	if err != nil || !ready || !start.Equal(baseline) || end.In(abeeDailyZone).Format("15:04:05") != "12:00:00" {
		t.Fatalf("first partial window=%s..%s ready=%v err=%v", start, end, ready, err)
	}
	for _, invalid := range []repo.AbeeGroupMembershipStatus{
		{State: repo.AbeeGroupLeft, Generation: 2, JoinedAt: joined},
		{State: repo.AbeeGroupJoined, Generation: 0, JoinedAt: joined},
		{State: repo.AbeeGroupJoined, Generation: 2},
		{State: repo.AbeeGroupJoined, Generation: 2, JoinedAt: joined.Add(time.Hour)},
	} {
		if _, err := AbeeTodoFormalBaseline(invalid, joined.Add(time.Minute)); err == nil {
			t.Fatalf("invalid membership produced baseline: %+v", invalid)
		}
	}
}

func TestNextAbeeTodoFormalWindowDoesNotReadOpenSlot(t *testing.T) {
	day := time.Date(2026, 10, 20, 0, 0, 0, 0, abeeDailyZone)
	for _, tc := range []struct {
		name, cursor, now, end string
		ready                  bool
	}{
		{"open slot", "11:55", "11:59", "", false},
		{"noon slot", "11:55", "12:00", "12:00", true},
		{"late recovery", "11:55", "14:00", "12:00", true},
		{"partial first slot", "09:03", "09:05", "", false},
		{"after noon", "12:00", "12:05", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parse := func(clock string) time.Time {
				value, err := time.ParseInLocation("15:04", clock, abeeDailyZone)
				if err != nil {
					t.Fatal(err)
				}
				return day.Add(time.Duration(value.Hour())*time.Hour + time.Duration(value.Minute())*time.Minute)
			}
			start, end, ready, err := NextAbeeTodoFormalWindow(parse(tc.cursor), parse(tc.now))
			if err != nil || ready != tc.ready || !start.Equal(parse(tc.cursor)) {
				t.Fatalf("window=%s..%s ready=%v err=%v", start, end, ready, err)
			}
			if ready && !end.Equal(parse(tc.end)) {
				t.Fatalf("end=%s, want %s", end, tc.end)
			}
			if !ready && !end.IsZero() {
				t.Fatalf("open slot unexpectedly has end=%s", end)
			}
		})
	}
}

func TestNextAbeeTodoFormalWindowRejectsFutureCursor(t *testing.T) {
	now := time.Now()
	if _, _, _, err := NextAbeeTodoFormalWindow(now.Add(time.Minute), now); err == nil {
		t.Fatal("future cursor was accepted")
	}
}
