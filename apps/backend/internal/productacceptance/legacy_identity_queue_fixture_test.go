package productacceptance

// Historical migration fixtures only. The application no longer registers,
// reads, acknowledges or reconciles these retired change queues.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Private, durable invalidation state. Rows are retained so a late duplicate
// acknowledgement can never consume a newer event with a reused revision.
type IdentityChange struct {
	UserID                      string
	Revision, CompletedRevision int64
	RequestedAt                 time.Time
	Attempts                    int
	LastError                   *string
}

func (s *Store) PendingIdentityChanges(ctx context.Context, limit int) ([]IdentityChange, error) {
	if limit < 1 || limit > 100 {
		return nil, ErrInvalidInput
	}
	rows := []IdentityChange{}
	err := s.db.WithContext(ctx).Table("product_acceptance_identity_changes").Where("revision>completed_revision AND next_attempt_at<=clock_timestamp()").Order("requested_at,user_id").Limit(limit).Find(&rows).Error
	return rows, err
}
func validIdentityChange(change IdentityChange) bool {
	id, err := uuid.Parse(change.UserID)
	return err == nil && id != uuid.Nil && change.Revision > 0
}
func (s *Store) AcknowledgeIdentityChange(ctx context.Context, change IdentityChange) (bool, error) {
	if !validIdentityChange(change) {
		return false, ErrInvalidInput
	}
	r := s.db.WithContext(ctx).Exec(`UPDATE product_acceptance_identity_changes SET completed_revision=?,attempts=0,last_error=NULL WHERE user_id=? AND revision=?`, change.Revision, change.UserID, change.Revision)
	return r.RowsAffected == 1, r.Error
}
func (s *Store) RetryIdentityChange(ctx context.Context, change IdentityChange, reason string) error {
	if !validIdentityChange(change) || reason == "" {
		return ErrInvalidInput
	}
	runes := []rune(reason)
	if len(runes) > 2000 {
		reason = string(runes[:2000])
	}
	return s.db.WithContext(ctx).Exec(`UPDATE product_acceptance_identity_changes SET attempts=attempts+1,last_error=?,next_attempt_at=clock_timestamp()+LEAST(300,power(2,LEAST(attempts,8))) * interval '1 second' WHERE user_id=? AND revision=? AND completed_revision<revision`, reason, change.UserID, change.Revision).Error
}

// No external effects or cached personnel facts: every requirement is refreshed
// from current committed sources under its own source lock. Parallel consumers
// are safe, and version-checked acknowledgement retains concurrent mutations.
func (s *Store) ReconcileIdentityChange(ctx context.Context, change IdentityChange, opts SourceOptions, now func() time.Time) error {
	if !validIdentityChange(change) || now == nil {
		return ErrInvalidInput
	}
	cursor := uuid.Nil.String()
	var failures []error
	for {
		var ids []string
		err := s.db.WithContext(ctx).Raw(`SELECT affected.requirement_id FROM (
 SELECT lower(rp.requirement_id::text) AS requirement_id FROM requirement_participants rp WHERE lower(rp.user_id::text)=?
 UNION SELECT h.requirement_id::text FROM product_acceptance_candidate_revisions h WHERE h.facts->>'executionPdId'=?
) affected WHERE affected.requirement_id>? AND
 (EXISTS(SELECT 1 FROM requirements r WHERE r.id::text=affected.requirement_id) OR EXISTS(SELECT 1 FROM product_acceptance_candidates c WHERE c.requirement_id::text=affected.requirement_id))
 AND NOT EXISTS(SELECT 1 FROM product_acceptance_claims cl WHERE cl.requirement_id::text=affected.requirement_id AND cl.state='committed')
 ORDER BY affected.requirement_id LIMIT 200`, change.UserID, change.UserID, cursor).Scan(&ids).Error
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return errors.Join(failures...)
		}
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return err
			}
			observed := now().UTC()
			if observed.IsZero() {
				return ErrInvalidInput
			}
			err := s.Transaction(ctx, func(tx *Store) error {
				if _, err := tx.RefreshRequirement(ctx, id, observed, opts); err != nil {
					if !errors.Is(err, gorm.ErrRecordNotFound) {
						return err
					}
					previous, e := tx.previousCandidate(ctx, id)
					if e != nil {
						return e
					}
					if previous == nil {
						return err
					}
					if previous.State == "paused" && previous.Reason == "requirement_deleted" {
						return nil
					}
					previous.State = "paused"
					previous.Reason = "requirement_deleted"
					previous.Revision++
					return tx.persistCandidate(ctx, *previous, observed)
				}
				return nil
			})
			if err != nil {
				failures = append(failures, fmt.Errorf("identity requirement %s: %w", id, err))
			}
			cursor = id
		}
	}
}
