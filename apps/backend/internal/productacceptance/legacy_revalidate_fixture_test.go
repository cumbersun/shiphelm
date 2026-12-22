package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

// Recheck external personnel/source mutations at both pool freeze and formal
// commit. These changes may not have passed through a work-item mutation hook.
// Only qualification changes invalidate the pool; ordinary renames do not.
func (s *Store) revalidateRunSources(ctx context.Context, run Run) error {
	if err := s.requireTransaction(); err != nil {
		return err
	}
	var options struct {
		RevalidateSources        bool
		Schedule                 string
		ReadBusinessFromNewTable bool
		AssetSources             []AssetSource
	}
	if err := json.Unmarshal(run.ConfigSnapshot, &options); err != nil {
		return err
	}
	if !options.RevalidateSources {
		return nil
	}
	observed := s.now().UTC()
	if observed.IsZero() {
		return ErrInvalidInput
	}
	start := time.Date(run.InitialWeekStart.Year(), run.InitialWeekStart.Month(), run.InitialWeekStart.Day(), 0, 0, 0, 0, shanghai()).UTC()
	if err := s.lockRunSourceDependencies(ctx, run, start); err != nil {
		return err
	}
	cursor := uuid.Nil.String()
	for {
		var ids []string
		if err := s.db.WithContext(ctx).Table("product_acceptance_candidates c").Select("c.requirement_id").Where(`c.requirement_id>? AND c.state='eligible' AND c.pd_completed_at>=? AND c.pd_completed_at<=? AND EXISTS(SELECT 1 FROM product_acceptance_candidate_revisions h WHERE h.requirement_id=c.requirement_id AND h.valid_from<=? AND (h.valid_until IS NULL OR h.valid_until>?) AND h.facts->>'state'='eligible') AND NOT EXISTS(SELECT 1 FROM product_acceptance_claims cl WHERE cl.requirement_id=c.requirement_id AND (cl.state='committed' OR cl.run_id IS DISTINCT FROM ?::uuid))`, cursor, start, run.CutoffAt, run.CutoffAt, run.CutoffAt, run.ID).Order("c.requirement_id").Limit(200).Scan(&ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		for _, id := range ids {
			// Retain the existing native requirement row lock for this legacy
			// revalidation path; no review source advisory lock is acquired.
			var requirementIDs []string
			if err := s.db.WithContext(ctx).Raw(`SELECT id::text FROM requirements WHERE id=? FOR SHARE`, id).Scan(&requirementIDs).Error; err != nil {
				return err
			}
			// A source writer may have changed projects while the batch-wide
			// dependency read was waiting. Same-space moves preserve eligibility,
			// but the newly committed project still needs protection through commit.
			var projectIDs []string
			if err := s.db.WithContext(ctx).Raw(`SELECT p.id::text FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id=? ORDER BY p.id FOR SHARE OF p`, id).Scan(&projectIDs).Error; err != nil {
				return err
			}
			if options.ReadBusinessFromNewTable {
				// Preserve the existing shared lock on the typed business rows.
				var businessIDs []string
				if err := s.db.WithContext(ctx).Raw(`SELECT business_id::text FROM requirement_business_line WHERE requirement_id=? AND business_type='LEAD' AND deleted_at IS NULL ORDER BY business_id FOR SHARE`, id).Scan(&businessIDs).Error; err != nil {
					return err
				}
			}
			if _, err := s.RefreshRequirement(ctx, id, observed, SourceOptions{Schedule: options.Schedule, ReadBusinessFromNewTable: options.ReadBusinessFromNewTable, AssetSources: options.AssetSources}); err != nil {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				// A hard-deleted source is an isolated candidate, not a failed SQL read.
				previous, e := s.previousCandidate(ctx, id)
				if e != nil {
					return e
				}
				if previous == nil {
					return err
				}
				previous.State = "paused"
				previous.Reason = "requirement_deleted"
				previous.Revision++
				if e := s.persistCandidate(ctx, *previous, observed); e != nil {
					return e
				}
			}
			cursor = id
		}
	}
}

// Protect qualification reads through the enclosing freeze/sample commit.
// Lock each table in a stable order. Projects protect workspace provenance;
// profiles precede users to match the resource-pool editor. Per-requirement
// processing must not reverse these shared dependency locks.
func (s *Store) lockRunSourceDependencies(ctx context.Context, run Run, start time.Time) error {
	scope := `SELECT c.requirement_id FROM product_acceptance_candidates c WHERE c.state='eligible'
 AND c.pd_completed_at>=? AND c.pd_completed_at<=?
 AND EXISTS(SELECT 1 FROM product_acceptance_candidate_revisions h WHERE h.requirement_id=c.requirement_id AND h.valid_from<=? AND (h.valid_until IS NULL OR h.valid_until>?) AND h.facts->>'state'='eligible')
 AND NOT EXISTS(SELECT 1 FROM product_acceptance_claims cl WHERE cl.requirement_id=c.requirement_id AND (cl.state='committed' OR cl.run_id IS DISTINCT FROM ?::uuid))`
	primary := `SELECT rp.user_id FROM requirement_participants rp WHERE rp.is_primary=TRUE AND rp.deleted_at IS NULL AND rp.requirement_id IN (` + scope + `)`
	queries := []string{
		`SELECT p.id::text FROM projects p WHERE p.id IN (SELECT r.project_id FROM requirements r WHERE r.id IN (` + scope + `)) ORDER BY p.id FOR SHARE OF p`,
		`SELECT p.user_id::text FROM resource_pool_profiles p WHERE p.user_id IN (` + primary + `) ORDER BY p.user_id FOR SHARE OF p`,
		`SELECT u.id::text FROM users u WHERE u.id IN (` + primary + `) ORDER BY u.id FOR SHARE OF u`,
		// Every PD participant can contribute a required acceptance task, so role
		// validity is a qualification dependency even for non-primary members.
		`SELECT r.id::text FROM roles r WHERE r.id IN (SELECT rp.role_id FROM requirement_participants rp WHERE rp.deleted_at IS NULL AND rp.requirement_id IN (` + scope + `)) ORDER BY r.id FOR SHARE OF r`,
		`SELECT b.id::text FROM business b WHERE b.id IN (SELECT c.business_id FROM product_acceptance_candidates c WHERE c.requirement_id IN (` + scope + `)) ORDER BY b.id FOR SHARE OF b`,
		`SELECT sp.id::text FROM spaces sp WHERE sp.id IN (SELECT p.space_id FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id IN (` + scope + `)) ORDER BY sp.id FOR SHARE OF sp`,
		`SELECT sb.business_id::text FROM space_business sb WHERE EXISTS(SELECT 1 FROM product_acceptance_candidates c JOIN requirements r ON r.id=c.requirement_id JOIN projects p ON p.id=r.project_id WHERE c.requirement_id IN (` + scope + `) AND c.business_id=sb.business_id AND p.space_id=sb.space_id) ORDER BY sb.business_id,sb.space_id FOR SHARE OF sb`,
	}
	for _, query := range queries {
		var ids []string
		if err := s.db.WithContext(ctx).Raw(query, start, run.CutoffAt, run.CutoffAt, run.CutoffAt, run.ID).Scan(&ids).Error; err != nil {
			return err
		}
	}
	return nil
}
