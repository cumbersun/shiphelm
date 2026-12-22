package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrStaleCandidate = errors.New("candidate eligibility changed before sampling commit")

type RunCandidate struct {
	RunID             string `gorm:"primaryKey"`
	RequirementID     string `gorm:"primaryKey"`
	Revision          int64
	Facts             json.RawMessage `gorm:"type:jsonb"`
	QualificationHash string
}

func (RunCandidate) TableName() string { return "product_acceptance_run_candidates" }

// Labels and provenance-row IDs are not sampling eligibility. A title edit
// must not reduce an otherwise valid group's denominator after the cutoff.
func qualificationHash(f CandidateFacts) (string, error) {
	content, err := qualificationContentHash(f)
	if err != nil {
		return "", err
	}
	return fingerprint(struct{ Content, EligibleFrom string }{content, f.EligibleFromRunDate})
}

// Separate actual qualification from its eligibility window. Display edits
// retain the same hash within the persisted batch.
func qualificationContentHash(f CandidateFacts) (string, error) {
	return fingerprint(struct {
		Business, Space, PD, State string
		Grade                      int
		Completed                  time.Time
		Snapshots, Tasks           []string
		LeaderReviewExcluded       bool `json:",omitempty"`
	}{f.BusinessID, f.SpaceID, f.ExecutionPDID, f.State, f.Grade, f.PDCompletedAt, f.SnapshotIDs, f.SourceTaskIDs, f.LeaderReviewExcluded})
}
func (s *Store) runCandidateCount(ctx context.Context, id string) (int, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&RunCandidate{}).Where("run_id=? AND COALESCE(facts->>'state','eligible')='eligible'", id).Count(&n).Error
	return int(n), err
}

// FreezeRun evaluates once into the batch pool and reserves only eligible
// requirements. Recovery reuses the persisted pool without reading live sources.
func (s *Store) FreezeRun(ctx context.Context, id, owner string, fence int64) (int, error) {
	count := 0
	err := s.Transaction(ctx, func(tx *Store) error {
		run, err := tx.RequireRunFence(ctx, id, owner, fence)
		if err != nil {
			return err
		}
		if run.State != "snapshotting" || run.CandidateSnapshotComplete {
			count, err = tx.runCandidateCount(ctx, id)
			return err
		}
		if run.InitialWeekStart.IsZero() {
			return fmt.Errorf("run has no trustworthy initial scope")
		}
		count, err = tx.freezeWeeklyRequirements(ctx, run)
		if err != nil {
			return err
		}
		if _, err := tx.RequireRunFence(ctx, id, owner, fence); err != nil {
			return err
		}
		return tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_runs SET candidate_snapshot_complete=true,updated_at=clock_timestamp() WHERE id=?`, id).Error
	})
	return count, err
}

// SampleRun commits both roles, including not-selected decisions, with the
// permanent participation receipts. Only frozen eligible rows participate;
// source edits and failures never discard the pool or draw again.
func (s *Store) SampleRun(ctx context.Context, id, owner string, fence int64) error {
	err := s.Transaction(ctx, func(tx *Store) error {
		run, err := tx.RequireRunFence(ctx, id, owner, fence)
		if err != nil {
			return err
		}
		if run.State != "snapshotting" {
			return nil
		}
		if !run.CandidateSnapshotComplete {
			return ErrInvalidState
		}
		if run.AlgorithmVersion != AlgorithmVersion {
			return fmt.Errorf("unsupported persisted sampling algorithm %q", run.AlgorithmVersion)
		}
		var random struct {
			Seed int64 `json:"seed"`
		}
		if err := json.Unmarshal(run.RandomState, &random); err != nil {
			return err
		}
		var frozen []RunCandidate
		if err := tx.db.WithContext(ctx).Where("run_id=? AND COALESCE(facts->>'state','eligible')='eligible'", id).Order("requirement_id").Find(&frozen).Error; err != nil {
			return err
		}
		facts := make([]CandidateFacts, 0, len(frozen))
		pool := make([]Candidate, 0, len(frozen))
		for _, row := range frozen {
			var claim Claim
			if err := tx.db.WithContext(ctx).Where("requirement_id=?", row.RequirementID).Take(&claim).Error; err != nil {
				return err
			}
			if claim.State != "reserved" || claim.RunID == nil || *claim.RunID != id {
				return ErrStaleCandidate
			}
			var f CandidateFacts
			if err := json.Unmarshal(row.Facts, &f); err != nil {
				return err
			}
			hash, err := qualificationHash(f)
			if err != nil {
				return err
			}
			if hash != row.QualificationHash {
				return ErrStaleCandidate
			}
			facts = append(facts, f)
			pool = append(pool, Candidate{ID: f.RequirementID, Business: f.BusinessID, PD: f.ExecutionPDID, Grade: f.Grade})
		}
		for _, role := range []Role{Owner, Leader} {
			rolePool := pool
			if role == Leader {
				rolePool = nil
				for i, f := range facts {
					if !f.LeaderReviewExcluded {
						rolePool = append(rolePool, pool[i])
					}
				}
			}
			sampled, err := Sample(rolePool, role, random.Seed)
			if err != nil {
				return err
			}
			selected := map[string]Selection{}
			for _, s := range sampled.Selected {
				selected[s.ID] = s
			}
			groups := map[string]Group{}
			for _, g := range sampled.Groups {
				groups[fmt.Sprintf("%s/%d", g.Business, g.Grade)] = g
			}
			for _, f := range facts {
				if role == Leader && f.LeaderReviewExcluded {
					continue
				}
				mode, state := "not_selected", "not_selected"
				if choice, ok := selected[f.RequirementID]; ok {
					mode = "random"
					state = "selected"
					if choice.Mandatory {
						mode = "mandatory"
					}
				}
				group, ok := groups[fmt.Sprintf("%s/%d", f.BusinessID, f.Grade)]
				if !ok {
					return fmt.Errorf("missing sampling group")
				}
				counts, err := json.Marshal(group)
				if err != nil {
					return err
				}
				body, err := json.Marshal(f)
				if err != nil {
					return err
				}
				if err := tx.db.WithContext(ctx).Exec(`INSERT INTO product_acceptance_selections(run_id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,state) VALUES (?,?,?,?,?,?::jsonb,?::jsonb,?)`, id, f.RequirementID, f.Revision, role, mode, string(body), string(counts), state).Error; err != nil {
					return err
				}
			}
		}
		if err := tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_claims SET state='committed' WHERE run_id=? AND state='reserved'`, id).Error; err != nil {
			return err
		}
		if _, err := tx.RequireRunFence(ctx, id, owner, fence); err != nil {
			return err
		}
		return tx.db.WithContext(ctx).Exec(`UPDATE product_acceptance_runs SET state='sampled',updated_at=clock_timestamp() WHERE id=?`, id).Error
	})
	if err != nil {
		return err
	}
	return nil
}
