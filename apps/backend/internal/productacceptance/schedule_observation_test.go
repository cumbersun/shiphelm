package productacceptance

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestScheduleObservationRejectsInvalidIntentBeforeDatabase(t *testing.T) {
	now := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	base := ScheduleObservationInput{ID: uuid.NewString(), Environment: "test", PolicyKey: "weekly-v1", ConfigurationKnown: true, Enabled: true, InitialWeekStart: "2026-11-02", ConfigFingerprint: "valid", ObservedAt: now, Now: now, ScheduledAt: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)}
	for _, tc := range []struct {
		name   string
		change func(*ScheduleObservationInput)
	}{
		{"missing identity", func(in *ScheduleObservationInput) { in.ID = "" }},
		{"missing observation", func(in *ScheduleObservationInput) { in.ObservedAt = time.Time{} }},
		{"backdated intention", func(in *ScheduleObservationInput) { in.ObservedAt = in.ScheduledAt; in.Now = in.ObservedAt }},
		{"future observation", func(in *ScheduleObservationInput) { in.ObservedAt = in.Now.Add(time.Second) }},
		{"outside initial scope", func(in *ScheduleObservationInput) { in.InitialWeekStart = "2026-11-09" }},
		{"invalid scope", func(in *ScheduleObservationInput) { in.InitialWeekStart = "2026-11-03" }},
		{"invalid weekday", func(in *ScheduleObservationInput) { in.ScheduledAt = in.ScheduledAt.AddDate(0, 0, -1) }},
		{"invalid minute", func(in *ScheduleObservationInput) { in.ScheduledAt = in.ScheduledAt.Add(time.Second) }},
		{"unknown fingerprint", func(in *ScheduleObservationInput) { in.ConfigFingerprint = " " }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.change(&in)
			if _, err := NewStore(nil).ObserveSchedulePlan(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("invalid intention reached database: %v", err)
			}
		})
	}
}
func TestUnobservedPlanCannotBeMissedInsideScheduledMinute(t *testing.T) {
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	_, _, err := NewStore(nil).RecordMissedSchedule(context.Background(), MissedScheduleInput{Environment: "test", PolicyKey: "weekly", ScheduledAt: at, DetectedAt: at.Add(30 * time.Second), ReasonCode: "unobserved_plan"})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("valid trigger minute marked missed: %v", err)
	}
}
