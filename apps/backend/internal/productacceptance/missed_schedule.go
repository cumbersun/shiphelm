package productacceptance

// Deprecated tracking API shapes remain for older clients; no schedule
// metadata is persisted. New scheduling uses only the runs table.
import (
	"context"
	"fmt"
	"strings"
	"time"
)

var ErrScheduleTrackingRetired = fmt.Errorf("%w: 漏跑登记功能已移除，请通过批次状态和运行日志确认执行结果", ErrInvalidState)

type MissedSchedule struct {
	ID                 string     `json:"id" gorm:"primaryKey"`
	Environment        string     `json:"-"`
	PolicyKey          string     `json:"policyKey"`
	WeekStart          time.Time  `json:"weekStart" gorm:"type:date"`
	ScheduledAt        time.Time  `json:"scheduledAt"`
	DetectedAt         time.Time  `json:"detectedAt"`
	ReasonCode         string     `json:"reasonCode"`
	State              string     `json:"state"`
	Version            int64      `json:"version"`
	HandledBy          *string    `json:"handledBy,omitempty"`
	HandlingReason     *string    `json:"handlingReason,omitempty"`
	HandledAt          *time.Time `json:"handledAt,omitempty"`
	IdempotencyKey     *string    `json:"-"`
	RequestFingerprint *string    `json:"-"`
}

type MissedScheduleInput struct {
	Environment, PolicyKey  string
	ScheduledAt, DetectedAt time.Time
	ReasonCode              string
}
type MissedSchedulesQuery struct {
	Environment, PolicyKey, Cursor, State string
	PageSize                              int
}
type MissedSchedulesPage struct {
	Items      []MissedSchedule `json:"items"`
	HasMore    bool             `json:"hasMore"`
	NextCursor string           `json:"nextCursor,omitempty"`
}
type ResolveMissedScheduleInput struct {
	ID, Environment, PolicyKey, Reason, IdempotencyKey string
	ExpectedVersion                                    int64
}

func (s *Store) RecordMissedSchedule(ctx context.Context, input MissedScheduleInput) (MissedSchedule, bool, error) {
	var out MissedSchedule
	if strings.TrimSpace(input.Environment) == "" || strings.TrimSpace(input.PolicyKey) == "" || input.ScheduledAt.IsZero() || input.DetectedAt.IsZero() || input.ScheduledAt.In(shanghai()).Weekday() != time.Friday || !input.ScheduledAt.Equal(input.ScheduledAt.Truncate(time.Minute)) || input.DetectedAt.Before(input.ScheduledAt) {
		return out, false, ErrInvalidInput
	}
	if (input.ReasonCode == "timer_late" || input.ReasonCode == "unobserved_plan") && input.DetectedAt.Before(input.ScheduledAt.Add(time.Minute)) {
		return out, false, ErrInvalidInput
	}
	switch input.ReasonCode {
	case "timer_late", "worker_busy", "establishment_failed", "unobserved_plan":
	default:
		return out, false, ErrInvalidInput
	}
	return out, false, ErrScheduleTrackingRetired
}
func (s *Store) MissedSchedules(ctx context.Context, actor ManagementActor, q MissedSchedulesQuery) (MissedSchedulesPage, error) {
	if err := authorizeManagement(actor); err != nil {
		return MissedSchedulesPage{}, err
	}
	return MissedSchedulesPage{}, ErrScheduleTrackingRetired
}
func (s *Store) ResolveMissedSchedule(ctx context.Context, actor ManagementActor, input ResolveMissedScheduleInput) (MissedSchedule, error) {
	if err := authorizeManagement(actor); err != nil {
		return MissedSchedule{}, err
	}
	return MissedSchedule{}, ErrScheduleTrackingRetired
}
