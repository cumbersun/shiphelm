package productacceptance

import (
	"context"
	"fmt"
)

// Validate the frozen destination, without replacing it with mutable source
// requirement fields. Hold these dependencies until the creation transaction
// commits; a failed destination remains a private generation error.
func (s *Store) validateCreationScope(ctx context.Context, facts FrozenFacts) error {
	if err := s.requireTransaction(); err != nil {
		return err
	}
	for _, check := range []struct {
		sql    string
		args   []any
		reason string
	}{
		{`SELECT id::text FROM business WHERE id=? AND status='ACTIVE' AND deleted_at IS NULL FOR SHARE`, []any{facts.BusinessID}, "frozen business is inactive or missing"},
		{`SELECT id::text FROM spaces WHERE id=? AND status='ACTIVE' AND deleted_at IS NULL FOR SHARE`, []any{facts.SpaceID}, "frozen space is inactive or missing"},
		{`SELECT business_id::text FROM space_business WHERE space_id=? AND business_id=? AND deleted_at IS NULL ORDER BY space_id,business_id FOR SHARE`, []any{facts.SpaceID, facts.BusinessID}, "frozen business is not bound to frozen space"},
	} {
		var ids []string
		if err := s.db.WithContext(ctx).Raw(check.sql, check.args...).Scan(&ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return fmt.Errorf("%w: %s", ErrInvalidState, check.reason)
		}
	}
	return nil
}
