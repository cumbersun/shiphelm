package productacceptance

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// NotifyScheduleFailure is an immediate operational notice, not a persisted
// schedule or catch-up command. Existing batch failures still use their normal
// recovery/delivery queues. The stable provider ID suppresses duplicate notices
// for the same occurrence, reason and recipient across replicas.
func (s *Store) NotifyScheduleFailure(ctx context.Context, scope AlertScope, scheduled time.Time, reason string, sender AlertSender) error {
	if err := validAlertScope(scope); err != nil {
		return err
	}
	if scheduled.IsZero() || sender == nil {
		return ErrInvalidInput
	}
	switch reason {
	case "timer_late", "worker_busy", "establishment_failed":
	default:
		return ErrInvalidInput
	}
	recipients, _, err := s.alertRecipients(ctx, scope)
	if err != nil {
		return err
	}
	var failures []error
	for _, recipient := range recipients {
		id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("acceptance-schedule/%s/%s/%s/%s/%s", scope.Environment, scope.PolicyKey, scheduled.UTC().Format(time.RFC3339), reason, recipient))).String()
		notice := AlertNotice{ID: id, RecipientID: recipient, Environment: scope.Environment, ScheduledAt: scheduled, HasActive: true, Details: []AlertNoticeDetail{{Stage: "schedule", ReasonCode: reason}}}
		message, err := sender.Send(ctx, notice)
		if err == nil && message == "" {
			err = errors.New("schedule notice provider returned no message identity")
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
