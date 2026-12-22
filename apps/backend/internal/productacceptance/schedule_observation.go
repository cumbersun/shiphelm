package productacceptance

// Deprecated compatibility metadata only. There are no observation/config
// tables and the worker never calls these retired entry points.
import (
	"context"
	"github.com/google/uuid"
	"strings"
	"time"
)

var ErrScheduleObservationInactive = ErrScheduleTrackingRetired

type ScheduleObservation struct {
	ID                      string `gorm:"primaryKey"`
	Environment, PolicyKey  string
	InitialWeekStart        time.Time `gorm:"type:date"`
	ConfigFingerprint       string
	ScheduledAt, ObservedAt time.Time
	State                   string
	ResolvedAt              *time.Time
	RunID, MissedScheduleID *string
}

type ScheduleObservationInput struct {
	ID, Environment, PolicyKey, InitialWeekStart, ConfigFingerprint string
	ConfigurationKnown, Enabled                                     bool
	ScheduledAt, ObservedAt, Now                                    time.Time
}

func (s *Store) ObserveSchedulePlan(ctx context.Context, input ScheduleObservationInput) (ScheduleObservation, error) {
	var out ScheduleObservation
	if strings.TrimSpace(input.Environment) == "" || strings.TrimSpace(input.PolicyKey) == "" || input.Now.IsZero() {
		return out, ErrInvalidInput
	}
	if input.ConfigurationKnown {
		if input.ObservedAt.IsZero() {
			if input.Enabled {
				return out, ErrInvalidInput
			}
			input.ObservedAt = input.Now
		}
		if input.ObservedAt.After(input.Now) {
			return out, ErrInvalidInput
		}
		input.ObservedAt = input.ObservedAt.UTC().Truncate(time.Microsecond)
	}
	var initial time.Time
	if input.ConfigurationKnown && input.Enabled {
		id, err := uuid.Parse(input.ID)
		if err != nil || id == uuid.Nil {
			return out, ErrInvalidInput
		}
		input.ID = id.String()
		initial, err = time.Parse("2006-01-02", input.InitialWeekStart)
		if err != nil || initial.Weekday() != time.Monday || initial.Format("2006-01-02") != input.InitialWeekStart || input.ScheduledAt.In(shanghai()).Weekday() != time.Friday || input.ScheduledAt.IsZero() || !input.ScheduledAt.Equal(input.ScheduledAt.Truncate(time.Minute)) || input.ObservedAt.IsZero() || input.ObservedAt.After(input.Now) || !input.ScheduledAt.After(input.ObservedAt) || initial.After(scheduleWeek(input.ScheduledAt)) || strings.TrimSpace(input.ConfigFingerprint) == "" || len(input.ConfigFingerprint) > 512 {
			return out, ErrInvalidInput
		}
		input.ObservedAt = input.ObservedAt.UTC().Truncate(time.Microsecond)
	}
	return out, ErrScheduleTrackingRetired
}

func (s *Store) RecordObservedScheduleFailure(context.Context, string, string, time.Time) error {
	return ErrScheduleTrackingRetired
}
