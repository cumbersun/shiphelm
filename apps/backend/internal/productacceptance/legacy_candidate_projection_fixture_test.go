package productacceptance

// Historical projection fixtures for pre-weekly tests only. The application
// evaluates into a run pool and never reads or writes these retired tables.
import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"time"
)

func (s *Store) previousCandidate(ctx context.Context, id string) (*CandidateFacts, error) {
	var row struct{ Facts json.RawMessage }
	err := s.db.WithContext(ctx).Table("product_acceptance_candidate_revisions").Select("facts").Where("requirement_id=?", id).Order("revision DESC").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var facts CandidateFacts
	if err := json.Unmarshal(row.Facts, &facts); err != nil {
		return nil, err
	}
	return &facts, nil
}

func nullableIdentity(value string) any {
	if value == "" {
		return nil
	}
	return value
}
func (s *Store) persistCandidate(ctx context.Context, facts CandidateFacts, at time.Time) error {
	body, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	snapshots, err := json.Marshal(facts.SnapshotIDs)
	if err != nil {
		return err
	}
	var grade any
	if facts.Grade >= 1 && facts.Grade <= 4 {
		grade = facts.Grade
	}
	var completed any
	if !facts.PDCompletedAt.IsZero() {
		completed = facts.PDCompletedAt
	}
	if err := s.db.WithContext(ctx).Exec(`UPDATE product_acceptance_candidate_revisions SET valid_until=? WHERE requirement_id=? AND valid_until IS NULL`, at, facts.RequirementID).Error; err != nil {
		return err
	}
	if err := s.db.WithContext(ctx).Exec(`INSERT INTO product_acceptance_candidate_revisions(requirement_id,revision,facts,valid_from) VALUES (?,?,?::jsonb,?)`, facts.RequirementID, facts.Revision, string(body), at).Error; err != nil {
		return err
	}
	return s.db.WithContext(ctx).Exec(`INSERT INTO product_acceptance_candidates(requirement_id,revision,business_id,grade,execution_pd_id,pd_completed_at,eligible_from_run_date,state,isolation_reason,snapshot_ids,updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?::jsonb,?) ON CONFLICT(requirement_id) DO UPDATE SET revision=EXCLUDED.revision,business_id=EXCLUDED.business_id,grade=EXCLUDED.grade,execution_pd_id=EXCLUDED.execution_pd_id,pd_completed_at=EXCLUDED.pd_completed_at,eligible_from_run_date=EXCLUDED.eligible_from_run_date,state=EXCLUDED.state,isolation_reason=EXCLUDED.isolation_reason,snapshot_ids=EXCLUDED.snapshot_ids,updated_at=EXCLUDED.updated_at`, facts.RequirementID, facts.Revision, nullableIdentity(facts.BusinessID), grade, nullableIdentity(facts.ExecutionPDID), completed, facts.EligibleFromRunDate, facts.State, facts.Reason, string(snapshots), at).Error
}
