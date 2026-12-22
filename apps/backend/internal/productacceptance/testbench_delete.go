package productacceptance

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The same scope lock is acquired before establishing a test run so that
// cleanup and batch creation cannot interleave in this environment.
const testBenchClearScope = "testbench-clear"

func (s *Store) ClearTestBenchRuns(ctx context.Context, actor ManagementActor, environment string) (int, error) {
	if err := authorizeManagement(actor); err != nil {
		return 0, err
	}
	if environment != "test" {
		return 0, ErrForbidden
	}

	count := 0
	err := s.Transaction(ctx, func(tx *Store) error {
		if err := tx.lockScheduleScope(ctx, environment, testBenchClearScope); err != nil {
			return err
		}
		db := tx.db.WithContext(ctx)
		var runs []struct {
			ID   string
			Busy bool
		}
		if err := db.Table("product_acceptance_runs").Select("id,COALESCE(lease_until>clock_timestamp(),false) AS busy").
			Where("environment=? AND policy_key LIKE ?", environment, TestBenchPolicyPrefix+"%").
			Order("id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&runs).Error; err != nil {
			return err
		}
		if len(runs) == 0 {
			return nil
		}
		ids := make([]string, 0, len(runs))
		for _, run := range runs {
			if run.Busy {
				return ErrConflict
			}
			ids = append(ids, run.ID)
		}

		for _, id := range ids {
			if err := deleteTestBenchRun(db, actor.UserID, id); err != nil {
				return err
			}
		}
		count = len(ids)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

func deleteTestBenchRun(db *gorm.DB, userID, id string) error {
	// Soft-delete the temporary tasks as usual. Their historical activity
	// and task-action audit can still refer to the archived mission IDs.
	if err := db.Exec(`UPDATE missions SET deleted_at=now(),updated_at=now(),updated_by=?
 WHERE deleted_at IS NULL AND id IN (SELECT mission_id FROM product_acceptance_selections WHERE run_id=?)`, userID, id).Error; err != nil {
		return err
	}
	for _, query := range []string{
		`WITH tasks AS (SELECT mission_id FROM product_acceptance_selections WHERE run_id=?)
 DELETE FROM product_acceptance_action_receipts
 WHERE mission_id IN (SELECT mission_id FROM tasks)
 OR (receipt_scope='notification' AND response->>'kind'='task'
     AND response->>'mission_id' IN (SELECT mission_id::text FROM tasks))`,
		`DELETE FROM mission_acceptance_records WHERE selection_id IN (SELECT id FROM product_acceptance_selections WHERE run_id=?)`,
		`DELETE FROM product_acceptance_action_receipts WHERE receipt_scope IN ('management','assignment') AND selection_id IN (SELECT id FROM product_acceptance_selections WHERE run_id=?)`,
		`DELETE FROM product_acceptance_selections WHERE run_id=?`,
		`DELETE FROM product_acceptance_claims WHERE run_id=?`,
		`DELETE FROM product_acceptance_run_candidates WHERE run_id=?`,
		`DELETE FROM product_acceptance_runs WHERE id=?`,
	} {
		if err := db.Exec(query, id).Error; err != nil {
			return err
		}
	}
	return nil
}
