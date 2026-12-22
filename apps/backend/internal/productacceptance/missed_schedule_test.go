package productacceptance

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMissedScheduleRejectsInvalidDetectionBeforeDatabase(t *testing.T) {
	scheduled := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	original := MissedScheduleInput{Environment: "test", PolicyKey: "weekly-v1", ScheduledAt: scheduled, DetectedAt: scheduled.Add(time.Minute), ReasonCode: "timer_late"}
	for _, tc := range []struct {
		name   string
		change func(*MissedScheduleInput)
	}{
		{"missing environment", func(in *MissedScheduleInput) { in.Environment = " " }},
		{"missing policy", func(in *MissedScheduleInput) { in.PolicyKey = "" }},
		{"not Friday", func(in *MissedScheduleInput) { in.ScheduledAt = scheduled.AddDate(0, 0, -1) }},
		{"not minute aligned", func(in *MissedScheduleInput) { in.ScheduledAt = scheduled.Add(time.Second) }},
		{"before schedule", func(in *MissedScheduleInput) { in.DetectedAt = scheduled.Add(-time.Second) }},
		{"timer still inside valid minute", func(in *MissedScheduleInput) { in.DetectedAt = scheduled.Add(30 * time.Second) }},
		{"unknown failure", func(in *MissedScheduleInput) { in.ReasonCode = "raw private details" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := original
			tc.change(&input)
			if _, _, err := NewStore(nil).RecordMissedSchedule(context.Background(), input); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("invalid detection reached database: %v", err)
			}
		})
	}
}
