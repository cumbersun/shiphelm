package review

import (
	"context"
	"strings"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

// validateRequirementSitesBaseline runs after the confirmation transaction has
// locked the requirement. A missing baseline is allowed only for recovery of
// confirmations already in progress before sites baselines were introduced.
func validateRequirementSitesBaseline(ctx context.Context, tx *gorm.DB, requirementID string, expected *[]string) error {
	if expected == nil {
		return nil
	}
	var current struct {
		Sites pq.StringArray `gorm:"column:info_review_sites;type:text[]"`
	}
	if err := tx.WithContext(ctx).Raw("SELECT info_review_sites FROM requirements WHERE id = ? AND deleted_at IS NULL", requirementID).Scan(&current).Error; err != nil {
		return err
	}
	if !sameSites(current.Sites, *expected) {
		return NewError(409, "REVIEW_SITES_CHANGED", "", false)
	}
	return nil
}

func sameSites(current, expected []string) bool {
	currentSet := make(map[string]struct{}, len(current))
	for _, site := range current {
		currentSet[strings.TrimSpace(site)] = struct{}{}
	}
	expectedSet := make(map[string]struct{}, len(expected))
	for _, site := range expected {
		expectedSet[strings.TrimSpace(site)] = struct{}{}
	}
	if len(currentSet) != len(expectedSet) {
		return false
	}
	for site := range currentSet {
		if _, ok := expectedSet[site]; !ok {
			return false
		}
	}
	return true
}
