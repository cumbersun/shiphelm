package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBusinessHierarchyRosterPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("disposable acceptance fixture missing", err)
	}
	testBusinessHierarchyRoster(t, db)
}

func testBusinessHierarchyRoster(t *testing.T, db *gorm.DB) {
	for _, change := range []string{"root_parent", "root_inactive", "middle_parent"} {
		t.Run(change, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			exec := func(q string, args ...any) {
				t.Helper()
				if err := db.WithContext(ctx).Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			root, middle, leaf, other := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			leader, pmo, req := uuid.NewString(), uuid.NewString(), uuid.NewString()
			key := "hierarchy-leader-" + uuid.NewString()
			exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, root, other)
			exec(`INSERT INTO business(id,parent_id,status) VALUES (?,?,'ACTIVE'),(?,?,'ACTIVE')`, middle, root, leaf, middle)
			exec(`INSERT INTO users(id,status,user_key) VALUES (?,'ACTIVE',?),(?,'ACTIVE',?)`, leader, key, pmo, "pmo-"+uuid.NewString())
			store := NewStore(db)
			config, _ := json.Marshal(map[string]any{"LeaderBusinesses": map[string][]string{key: {root}}, "PMOUserID": pmo})
			run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "hierarchy-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC), ConfigSnapshot: config, Seed: 17})
			if err != nil {
				t.Fatal(err)
			}
			lease, err := store.AcquireRunLease(ctx, run.ID, "hierarchy-worker", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			facts, _ := json.Marshal(FrozenFacts{RequirementID: req, BusinessID: leaf})
			exec(`INSERT INTO product_acceptance_run_candidates(run_id,requirement_id,revision,facts,qualification_hash) VALUES (?,?,1,?::jsonb,'fixture')`, run.ID, req, string(facts))
			exec(`UPDATE product_acceptance_runs SET candidate_snapshot_complete=true WHERE id=?`, run.ID)
			gate := db.WithContext(ctx).Begin()
			if gate.Error != nil {
				t.Fatal(gate.Error)
			}
			defer gate.Rollback()
			lockKey := "hierarchy-snapshot/" + uuid.NewString()
			var gatePID int
			if err := gate.Raw(`SELECT pg_backend_pid()`).Scan(&gatePID).Error; err != nil {
				t.Fatal(err)
			}
			if err := gate.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?,0))`, lockKey).Error; err != nil {
				t.Fatal(err)
			}
			exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION acceptance_test_hierarchy_pause() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.id='%s'::uuid AND OLD.reviewer_roster IS NULL AND NEW.reviewer_roster IS NOT NULL THEN PERFORM pg_advisory_xact_lock(hashtextextended('%s',0)); END IF; RETURN NEW; END $$`, run.ID, lockKey))
			exec(`CREATE TRIGGER acceptance_test_hierarchy_pause BEFORE UPDATE ON product_acceptance_runs FOR EACH ROW EXECUTE FUNCTION acceptance_test_hierarchy_pause()`)
			defer func() {
				if err := db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_hierarchy_pause ON product_acceptance_runs`).Error; err != nil {
					t.Error(err)
				}
				if err := db.Exec(`DROP FUNCTION IF EXISTS acceptance_test_hierarchy_pause()`).Error; err != nil {
					t.Error(err)
				}
			}()
			type snapshotResult struct {
				roster ReviewerRoster
				err    error
			}
			done := make(chan snapshotResult, 1)
			go func() {
				roster, err := store.SnapshotRunRoster(ctx, run.ID, "hierarchy-worker", lease.FencingToken)
				done <- snapshotResult{roster, err}
				close(done)
			}()
			defer func() { gate.Rollback(); cancel(); <-done }()
			ticker := time.NewTicker(5 * time.Millisecond)
			defer ticker.Stop()
			for {
				var waiting bool
				if err := db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE ?=ANY(pg_blocking_pids(pid)))`, gatePID).Scan(&waiting).Error; err != nil {
					t.Fatal(err)
				}
				if waiting {
					break
				}
				select {
				case result := <-done:
					t.Fatal("snapshot did not reach write gate", result.err)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-ticker.C:
				}
			}
			query, args := `UPDATE business SET parent_id=? WHERE id=?`, []any{other, root}
			if change == "root_inactive" {
				query, args = `UPDATE business SET status='INACTIVE' WHERE id=?`, []any{root}
			}
			if change == "middle_parent" {
				args = []any{other, middle}
			}
			err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if err := tx.Exec(`SET LOCAL lock_timeout='150ms'`).Error; err != nil {
					return err
				}
				return tx.Exec(query, args...).Error
			})
			var state interface{ SQLState() string }
			if !errors.As(err, &state) || state.SQLState() != "55P03" {
				t.Fatal("hierarchy changed after roster read but before snapshot commit", err)
			}
			if err := gate.Rollback().Error; err != nil {
				t.Fatal(err)
			}
			result := <-done
			if result.err != nil || result.roster.Leaders[leaf] != leader || len(result.roster.BusinessPaths[leaf]) != 3 {
				t.Fatal("snapshot failed", result.roster, result.err)
			}
			// The same edit is allowed after commit; recovery retains the frozen path and person.
			exec(query, args...)
			recovered, err := store.SnapshotRunRoster(ctx, run.ID, "hierarchy-worker", lease.FencingToken)
			if err != nil || recovered.Leaders[leaf] != leader || len(recovered.BusinessPaths[leaf]) != 3 || recovered.BusinessPaths[leaf][2] != root {
				t.Fatal("recovery re-resolved changed hierarchy", recovered, err)
			}
		})
	}
}
