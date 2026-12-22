package productacceptance

// Historical migration fixtures only. The application no longer registers,
// reads, acknowledges or reconciles these retired change queues.

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// SourceChange is private durable work keyed by requirement, independent of
// personnel fan-out. Retained revisions prevent obsolete acknowledgements.
type SourceChange struct {
	RequirementID               string
	Revision, CompletedRevision int64
	RequestedAt                 time.Time
	Attempts                    int
	LastError                   *string
}

func validSourceChange(change SourceChange) bool {
	id, err := uuid.Parse(change.RequirementID)
	return err == nil && id != uuid.Nil && change.Revision > 0
}
func (s *Store) PendingSourceChanges(ctx context.Context, limit int) ([]SourceChange, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalidInput
	}
	rows := []SourceChange{}
	err := s.db.WithContext(ctx).Table("product_acceptance_source_changes").Where("revision>completed_revision AND next_attempt_at<=clock_timestamp()").Order("requested_at,requirement_id").Limit(limit).Find(&rows).Error
	return rows, err
}
func (s *Store) AcknowledgeSourceChange(ctx context.Context, change SourceChange) (bool, error) {
	if !validSourceChange(change) {
		return false, ErrInvalidInput
	}
	r := s.db.WithContext(ctx).Exec(`UPDATE product_acceptance_source_changes SET completed_revision=?,attempts=0,last_error=NULL WHERE requirement_id=? AND revision=?`, change.Revision, change.RequirementID, change.Revision)
	return r.RowsAffected == 1, r.Error
}
func (s *Store) RetrySourceChange(ctx context.Context, change SourceChange, reason string) error {
	if !validSourceChange(change) || reason == "" {
		return ErrInvalidInput
	}
	runes := []rune(reason)
	if len(runes) > 2000 {
		reason = string(runes[:2000])
	}
	return s.db.WithContext(ctx).Exec(`UPDATE product_acceptance_source_changes SET attempts=attempts+1,last_error=?,next_attempt_at=clock_timestamp()+LEAST(300,power(2,LEAST(attempts,8))) * interval '1 second' WHERE requirement_id=? AND revision=? AND completed_revision<revision`, reason, change.RequirementID, change.Revision).Error
}
func (s *Store) ReconcileSourceChange(ctx context.Context, change SourceChange, opts SourceOptions, observed time.Time) error {
	if !validSourceChange(change) || observed.IsZero() {
		return ErrInvalidInput
	}
	return s.Transaction(ctx, func(tx *Store) error {
		if _, err := tx.RefreshRequirement(ctx, change.RequirementID, observed.UTC(), opts); err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			previous, e := tx.previousCandidate(ctx, change.RequirementID)
			if e != nil {
				return e
			}
			// A never-qualified, deleted requirement has no candidate to isolate.
			if previous == nil || previous.State == "paused" && previous.Reason == "requirement_deleted" {
				return nil
			}
			previous.State = "paused"
			previous.Reason = "requirement_deleted"
			previous.Revision++
			return tx.persistCandidate(ctx, *previous, observed.UTC())
		}
		return nil
	})
}
