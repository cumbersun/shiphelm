package productacceptance

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func testCandidateSpace(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	cutoff := time.Date(2040, 1, 6, 9, 0, 0, 0, time.UTC)
	for _, scenario := range []string{"missing_space", "inactive_space", "deleted_space", "deleted_binding", "wrong_space", "valid"} {
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			defer tx.Rollback()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			store := NewStore(tx)
			store.now = func() time.Time { return cutoff.Add(-2 * time.Hour) }
			req, _ := seedManagementCandidate(t, tx, store)
			before, err := store.previousCandidate(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			var mutation string
			args := []any{before.SpaceID}
			switch scenario {
			case "missing_space":
				mutation = `DELETE FROM spaces WHERE id=?`
			case "inactive_space":
				mutation = `UPDATE spaces SET status='INACTIVE' WHERE id=?`
			case "deleted_space":
				mutation = `UPDATE spaces SET deleted_at=clock_timestamp() WHERE id=?`
			case "deleted_binding":
				mutation = `UPDATE space_business SET deleted_at=clock_timestamp() WHERE space_id=? AND business_id=?`
				args = append(args, before.BusinessID)
			case "wrong_space":
				mutation = `UPDATE space_business SET space_id=? WHERE space_id=? AND business_id=?`
				other := uuid.NewString()
				if err := tx.Exec(`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE')`, other).Error; err != nil {
					t.Fatal(err)
				}
				args = []any{other, before.SpaceID, before.BusinessID}
			}
			if mutation != "" {
				if err := tx.Exec(mutation, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			facts, err := store.RefreshRequirement(ctx, req, cutoff.Add(-time.Hour), SourceOptions{Schedule: "17:00"})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "valid" {
				if facts.State != "eligible" {
					t.Fatal("valid destination excluded", facts)
				}
				return
			}
			if facts.State != "quarantined" {
				t.Fatal("invalid destination entered denominator", scenario, facts)
			}
			store.now = func() time.Time { return cutoff.Add(time.Minute) }
			run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "space-pool-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: "2040-01-02", ScheduledAt: cutoff, ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`), Seed: 77})
			if err != nil {
				t.Fatal(err)
			}
			lease, err := store.AcquireRunLease(ctx, run.ID, "space-worker", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.FreezeRun(ctx, run.ID, "space-worker", lease.FencingToken); err != nil {
				t.Fatal(err)
			}
			var count int64
			if err := tx.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", run.ID, req).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("isolated source froze into pool", count, err)
			}
			if err := tx.Table("product_acceptance_claims").Where("requirement_id=?", req).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("isolated source consumed participation", count, err)
			}
			// Repair after the cutoff must not backfill the frozen denominator.
			if err := tx.Exec(`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE') ON CONFLICT(id) DO UPDATE SET status='ACTIVE',deleted_at=NULL`, before.SpaceID).Error; err != nil {
				t.Fatal(err)
			}
			if err := tx.Exec(`UPDATE space_business SET space_id=?,deleted_at=NULL WHERE business_id=?`, before.SpaceID, before.BusinessID).Error; err != nil {
				t.Fatal(err)
			}
			facts, err = store.RefreshRequirement(ctx, req, cutoff.Add(2*time.Minute), SourceOptions{Schedule: "17:00"})
			if err != nil || facts.State != "eligible" || facts.EligibleFromRunDate != "2040-01-13" {
				t.Fatal("scope repair backfilled original Friday", facts, err)
			}
			if _, err := store.FreezeRun(ctx, run.ID, "space-worker", lease.FencingToken); err != nil {
				t.Fatal(err)
			}
			if err := tx.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", run.ID, req).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("repair changed frozen pool", count, err)
			}
			store.now = func() time.Time { return cutoff.AddDate(0, 0, 7).Add(time.Minute) }
			next, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: run.Environment, PolicyKey: "weekly", InitialWeekStart: "2040-01-02", ScheduledAt: cutoff.AddDate(0, 0, 7), ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`), Seed: 78})
			if err != nil {
				t.Fatal(err)
			}
			nextLease, err := store.AcquireRunLease(ctx, next.ID, "space-worker", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.FreezeRun(ctx, next.ID, "space-worker", nextLease.FencingToken); err != nil {
				t.Fatal(err)
			}
			if err := tx.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", next.ID, req).Count(&count).Error; err != nil || count != 1 {
				t.Fatal("scope repair missing from next batch", count, err)
			}
		})
	}
	t.Run("required space storage errors are not empty results", func(t *testing.T) {
		tx := db.Begin()
		defer tx.Rollback()
		store := NewStore(tx)
		store.now = func() time.Time { return cutoff.Add(-2 * time.Hour) }
		req, _ := seedManagementCandidate(t, tx, store)
		if err := tx.Exec(`ALTER TABLE spaces RENAME TO acceptance_missing_spaces`).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := store.RefreshRequirement(ctx, req, cutoff.Add(-time.Hour), SourceOptions{Schedule: "17:00"}); err == nil {
			t.Fatal("missing scope storage became normal isolation")
		}
	})
}
