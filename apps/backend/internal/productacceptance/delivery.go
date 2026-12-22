package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Delivery struct {
	ID                               string `gorm:"primaryKey"`
	MissionID, RecipientID, EventKey string
	Payload                          json.RawMessage `gorm:"type:jsonb"`
	State                            string
	AttemptCount                     int
	NextAttemptAt                    time.Time
	LeaseOwner                       *string
	LeaseToken                       int64
	LeaseUntil                       *time.Time
	MessageID                        *string
}

type DeliveryPayload struct {
	MissionID          string    `json:"missionId"`
	MissionNo          string    `json:"missionNo"`
	Title              string    `json:"title"`
	SpaceID            string    `json:"spaceId"`
	RequirementID      string    `json:"requirementId"`
	RequirementURL     string    `json:"requirementUrl"`
	AssignmentState    string    `json:"assignmentState"`
	PlannedEndAt       time.Time `json:"plannedEndAt"`
	WorkingDays        int       `json:"workingDays,omitempty"`
	NotificationFormat string    `json:"notificationFormat,omitempty"`
}

type DeliverySender interface {
	Send(context.Context, Delivery) (string, error)
}

// Claiming one intent immediately before sending prevents later items in a
// prefetched batch from expiring while earlier network calls are in flight.
func (s *Store) ClaimDelivery(ctx context.Context, owner string, ttl time.Duration) (*Delivery, error) {
	if strings.TrimSpace(owner) == "" || ttl < time.Millisecond {
		return nil, ErrInvalidInput
	}
	var row Delivery
	result := s.claimNotification(ctx, "task", AlertScope{}, owner, ttl, &row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return &row, nil
}
func deliveryRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 8 {
		attempt = 8
	}
	delay := 30 * time.Second * time.Duration(1<<uint(attempt-1))
	if delay > time.Hour {
		return time.Hour
	}
	return delay
}
func (s *Store) FinishDelivery(ctx context.Context, d Delivery, state, messageID, diagnostic string) error {
	if d.LeaseOwner == nil || (state != "sent" && state != "error" && state != "skipped") || (state == "sent" && strings.TrimSpace(messageID) == "") {
		return ErrInvalidInput
	}
	return s.finishNotification(ctx, "task", d.ID, *d.LeaseOwner, d.LeaseToken, d.AttemptCount, state, messageID, diagnostic)
}

// ProcessDelivery keeps the external call outside every database transaction.
// Send uses the delivery ID as the provider's stable idempotency UUID. An
// uncertain send/ack response reuses that identity; it never creates a new task.
func (s *Store) ProcessDelivery(ctx context.Context, owner string, sender DeliverySender) (bool, error) {
	if s.inTx {
		return false, ErrInvalidState
	}
	if sender == nil {
		return false, ErrInvalidInput
	}
	d, err := s.ClaimDelivery(ctx, owner, 2*time.Minute)
	if err != nil || d == nil {
		return false, err
	}
	var current int64
	err = s.db.WithContext(ctx).Table("mission_acceptance_records ar").Joins("JOIN missions m ON m.id=ar.mission_id").Where("ar.mission_id=? AND ar.reviewer_id=? AND m.deleted_at IS NULL AND m.status NOT IN ('canceled','completed')", d.MissionID, d.RecipientID).Count(&current).Error
	if err != nil {
		return true, errors.Join(err, s.FinishDelivery(ctx, *d, "error", "", err.Error()))
	}
	if current != 1 {
		return true, s.FinishDelivery(ctx, *d, "skipped", "", "task completed, canceled, deleted or assignee superseded")
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	message, sendErr := sender.Send(sendCtx, *d)
	cancel()
	if sendErr == nil && strings.TrimSpace(message) == "" {
		sendErr = fmt.Errorf("notification provider returned no message identity")
	}
	if sendErr != nil {
		return true, errors.Join(sendErr, s.FinishDelivery(ctx, *d, "error", "", sendErr.Error()))
	}
	return true, s.FinishDelivery(ctx, *d, "sent", message, "")
}
