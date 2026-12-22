package logic

import (
	"testing"
	"time"
)

func TestAbeeTodoScheduleUsesRecognitionTimeInUTC8(t *testing.T) {
	for _, tc := range []struct{ recognized, create, deadline string }{
		{"2026-10-18T16:00:00Z", "2026-10-19T13:00:00+08:00", "2026-10-20"},
		{"2026-10-19T11:59:59.999999999+08:00", "2026-10-19T13:00:00+08:00", "2026-10-20"},
		{"2026-10-19T04:00:00Z", "2026-10-20T06:00:00+08:00", "2026-10-20"},
		{"2026-12-31T23:59:59+08:00", "2027-01-01T06:00:00+08:00", "2027-01-01"},
		{"2028-02-28T12:00:00+08:00", "2028-02-29T06:00:00+08:00", "2028-02-29"},
	} {
		t.Run(tc.recognized, func(t *testing.T) {
			recognized, err := time.Parse(time.RFC3339Nano, tc.recognized)
			if err != nil {
				t.Fatal(err)
			}
			got, err := PrepareAbeeTodoSchedule(recognized, recognized, "ou_sender", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if got.CreateAfter.Format(time.RFC3339) != tc.create || got.DueDate != tc.deadline || got.AssigneeOpenID != "ou_sender" {
				t.Fatalf("schedule = %+v, want create=%s deadline=%s sender fallback", got, tc.create, tc.deadline)
			}
		})
	}
}

func TestAbeeTodoSchedulePreservesExplicitAssigneeAndDate(t *testing.T) {
	recognized := time.Date(2026, 10, 19, 18, 0, 0, 0, time.UTC)
	got, err := PrepareAbeeTodoSchedule(recognized, recognized, "ou_sender", "ou_owner", "2026-10-25")
	if err != nil || got.AssigneeOpenID != "ou_owner" || got.DueDate != "2026-10-25" {
		t.Fatalf("explicit values lost: %+v err=%v", got, err)
	}
}

func TestAbeeTodoScheduleRejectsMissingIdentityAndInvalidDates(t *testing.T) {
	for _, tc := range []struct {
		sender, assignee, due string
		recognized            time.Time
	}{
		{sender: "ou_sender"},
		{recognized: time.Now()},
		{recognized: time.Now(), sender: "ou_sender", due: "2026-02-30"},
		{recognized: time.Now(), sender: "ou_sender", due: "明天"},
		{recognized: time.Now(), sender: "ou_sender", due: "2026-1-2"},
	} {
		if _, err := PrepareAbeeTodoSchedule(tc.recognized, tc.recognized, tc.sender, tc.assignee, tc.due); err == nil {
			t.Fatalf("accepted invalid schedule: %+v", tc)
		}
	}
}

func TestAbeeTodoLateRecognitionKeepsSourceDayDeadline(t *testing.T) {
	source := time.Date(2026, 10, 19, 18, 0, 0, 0, abeeDailyZone)
	recognized := source.Add(15 * time.Hour)
	got, err := PrepareAbeeTodoSchedule(source, recognized, "ou_sender", "", "")
	if err != nil || got.DueDate != "2026-10-20" || got.CreateAfter.Format(time.RFC3339) != "2026-10-20T13:00:00+08:00" {
		t.Fatalf("late recognition shifted source deadline or batch: %+v %v", got, err)
	}
	if _, err := PrepareAbeeTodoSchedule(recognized, source, "ou_sender", "", ""); err == nil {
		t.Fatal("recognition before source creation was accepted")
	}
	morning := time.Date(2026, 10, 19, 10, 0, 0, 0, abeeDailyZone)
	afternoon := morning.Add(3 * time.Hour)
	got, err = PrepareAbeeTodoSchedule(morning, afternoon, "ou_sender", "", "")
	if err != nil || got.DueDate != "2026-10-20" || got.CreateAfter.Format(time.RFC3339) != "2026-10-20T06:00:00+08:00" {
		t.Fatalf("late afternoon recognition used source time as creation batch: %+v %v", got, err)
	}
}
