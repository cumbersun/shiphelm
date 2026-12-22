package productacceptance

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"time"
)

type BootstrapInput struct {
	InitialWeekStart string
	Source           SourceOptions
	Now              func() time.Time
}
type BootstrapProgress struct{ Refreshed int }

// BootstrapCandidates backfills the first deployment week's completed sources
// before any future timer is armed. UUID keyset pagination is bounded by the
// initial scan's high-water identity and observation time, not OFFSET.
func (s *Store) BootstrapCandidates(ctx context.Context, input BootstrapInput) (BootstrapProgress, error) {
	out := BootstrapProgress{}
	initial, err := time.ParseInLocation("2006-01-02", input.InitialWeekStart, shanghai())
	if err != nil || initial.Weekday() != time.Monday || initial.Format("2006-01-02") != input.InitialWeekStart || input.Now == nil {
		return out, ErrInvalidInput
	}
	observed := input.Now().UTC()
	if observed.IsZero() {
		return out, ErrInvalidInput
	}
	if _, err := NextFriday(observed, input.Source.Schedule); err != nil {
		return out, err
	}
	query := s.db.WithContext(ctx).Table("requirements r").Select("r.id").Where(`r.deleted_at IS NULL AND EXISTS(SELECT 1 FROM work_items wi WHERE lower(wi.requirement_id::text)=r.id::text AND wi.deleted_at IS NULL AND wi.status='completed' AND wi.completed_at>=? AND wi.completed_at<=?)`, initial.UTC(), observed)
	var bound struct{ ID string }
	result := query.Order("r.id DESC").Limit(1).Find(&bound)
	if result.Error != nil {
		return out, result.Error
	}
	if result.RowsAffected == 0 {
		return out, nil
	}
	cursor := uuid.Nil.String()
	for {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		var ids []string
		if err := s.db.WithContext(ctx).Table("requirements r").Select("r.id").Where(`r.deleted_at IS NULL AND r.id>? AND r.id<=? AND EXISTS(SELECT 1 FROM work_items wi WHERE lower(wi.requirement_id::text)=r.id::text AND wi.deleted_at IS NULL AND wi.status='completed' AND wi.completed_at>=? AND wi.completed_at<=?)`, cursor, bound.ID, initial.UTC(), observed).Order("r.id").Limit(200).Scan(&ids).Error; err != nil {
			return out, err
		}
		if len(ids) == 0 {
			return out, nil
		}
		for _, id := range ids {
			if _, err := s.RefreshRequirement(ctx, id, input.Now().UTC(), input.Source); err != nil {
				return out, fmt.Errorf("bootstrap requirement %s: %w", id, err)
			}
			out.Refreshed++
			cursor = id
		}
	}
}
