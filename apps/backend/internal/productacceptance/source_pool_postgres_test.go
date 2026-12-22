package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSourceGradeAndBusinessPoolChangesPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance accounting fixture")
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
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_accounting_") {
		t.Fatal("dedicated accounting fixture required", err)
	}
	for _, tc := range []struct {
		name, stage string
		readTyped   bool
	}{
		{"legacy before freeze", "before freeze", false},
		{"legacy after freeze", "after freeze before commit", false},
		{"typed before freeze", "before freeze", true},
		{"typed after freeze", "after freeze before commit", true},
	} {
		stage := tc.stage
		t.Run(tc.name, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			ctx := context.Background()
			store := NewStore(tx)
			cutoff := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
			observed := cutoff.Add(-24 * time.Hour)
			store.now = func() time.Time { return observed }
			opts := SourceOptions{Schedule: "17:00", ReadBusinessFromNewTable: tc.readTyped}
			exec := func(q string, args ...any) {
				t.Helper()
				if err := tx.Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			changed, _ := seedManagementCandidate(t, tx, store)
			healthy, _ := seedManagementCandidate(t, tx, store)
			var oldBusiness string
			if err := tx.Table("requirements").Select("lead_business_id").Where("id=?", changed).Scan(&oldBusiness).Error; err != nil {
				t.Fatal(err)
			}
			nextBusiness, finalBusiness := uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, nextBusiness, finalBusiness)
			move := func(id, business, grade string) {
				t.Helper()
				exec(`INSERT INTO space_business(space_id,business_id) SELECT p.space_id,? FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id=? ON CONFLICT DO NOTHING`, business, id)
				if tc.readTyped {
					// Leave the legacy lead field untouched: the typed read path must
					// follow its own authoritative business mapping.
					exec(`UPDATE requirements SET info_review_complexity=? WHERE id=?`, grade, id)
					exec(`UPDATE requirement_business_line SET deleted_at=clock_timestamp() WHERE requirement_id=? AND business_type='LEAD' AND deleted_at IS NULL`, id)
					exec(`INSERT INTO requirement_business_line(requirement_id,business_id,business_type) VALUES (?,?,'LEAD')`, id, business)
				} else {
					exec(`UPDATE requirements SET lead_business_id=?,info_review_complexity=? WHERE id=?`, business, grade, id)
				}
				facts, err := store.RefreshRequirement(ctx, id, observed, opts)
				if err != nil || facts.State != "eligible" || facts.BusinessID != business {
					t.Fatal("changed source not qualified", facts, err)
				}
			}
			move(changed, oldBusiness, "L2")
			move(healthy, oldBusiness, "L2")
			// The old line/L2 history exists, but only the new line/L3 is current.
			observed = cutoff.Add(-time.Hour)
			move(changed, nextBusiness, "L3")
			establish := func(at time.Time) (Run, int64) {
				t.Helper()
				snapshot, err := json.Marshal(map[string]any{"Schedule": "17:00", "RevalidateSources": true, "ReadBusinessFromNewTable": tc.readTyped})
				if err != nil {
					t.Fatal(err)
				}
				run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "pool-changes", PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: at, ConfigSnapshot: snapshot, Seed: 37})
				if err != nil {
					t.Fatal(err)
				}
				lease, err := store.AcquireRunLease(ctx, run.ID, "pool-worker", time.Minute)
				if err != nil {
					t.Fatal(err)
				}
				return run, lease.FencingToken
			}
			observed = cutoff.Add(time.Minute)
			run, fence := establish(cutoff)
			if n, err := store.FreezeRun(ctx, run.ID, "pool-worker", fence); err != nil || n != 2 {
				t.Fatal("new pools must freeze two sources", n, err)
			}
			var frozen []RunCandidate
			if err := tx.Where("run_id=?", run.ID).Find(&frozen).Error; err != nil {
				t.Fatal(err)
			}
			for _, row := range frozen {
				var facts CandidateFacts
				if err := json.Unmarshal(row.Facts, &facts); err != nil {
					t.Fatal(err)
				}
				if row.RequirementID == changed && (facts.BusinessID != nextBusiness || facts.Grade != 3) {
					t.Fatal("old business or grade entered frozen pool", facts)
				}
			}
			if stage == "after freeze before commit" {
				observed = cutoff.Add(2 * time.Minute)
				move(changed, finalBusiness, "L4")
				if err := store.SampleRun(ctx, run.ID, "pool-worker", fence); !errors.Is(err, ErrStaleCandidate) {
					t.Fatal("stale group committed", err)
				}
				for _, table := range []string{"product_acceptance_run_candidates", "product_acceptance_selections", "product_acceptance_claims"} {
					var n int64
					if err := tx.Table(table).Where("run_id=?", run.ID).Count(&n).Error; err != nil || n != 0 {
						t.Fatal("stale computation retained private state", table, n, err)
					}
				}
				var retained Run
				if err := tx.Take(&retained, "id=?", run.ID).Error; err != nil {
					t.Fatal(err)
				}
				if retained.CandidateSnapshotComplete || retained.State != "snapshotting" || !reflect.DeepEqual(run.RandomState, retained.RandomState) || !reflect.DeepEqual(run.ConfigSnapshot, retained.ConfigSnapshot) {
					t.Fatal("stale pool changed frozen run identity", retained)
				}
				if n, err := store.FreezeRun(ctx, run.ID, "pool-worker", fence); err != nil || n != 1 {
					t.Fatal("healthy source did not continue alone", n, err)
				}
			}
			if err := store.SampleRun(ctx, run.ID, "pool-worker", fence); err != nil {
				t.Fatal(err)
			}
			type decision struct {
				RequirementID            string
				Role                     Role
				Mode                     string
				FrozenFacts, GroupCounts json.RawMessage
			}
			var rows []decision
			if err := tx.Table("product_acceptance_selections").Where("run_id=?", run.ID).Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			expected := 4
			if stage == "after freeze before commit" {
				expected = 2
			}
			if len(rows) != expected {
				t.Fatal("wrong role decision count", len(rows))
			}
			for _, row := range rows {
				var group Group
				if err := json.Unmarshal(row.GroupCounts, &group); err != nil {
					t.Fatal(err)
				}
				business, grade, percent, mode := oldBusiness, 2, 20, "random"
				if row.Role == Owner {
					percent = 30
				}
				if row.RequirementID == changed {
					if stage != "before freeze" {
						t.Fatal("post-cutoff change remained in current batch")
					}
					business, grade, percent = nextBusiness, 3, 30
					if row.Role == Owner {
						percent, mode = 100, "mandatory"
					}
				} else if row.RequirementID != healthy {
					t.Fatal("unrelated source", row.RequirementID)
				}
				if group.Business != business || group.Grade != grade || group.Percent != percent || group.Population != 1 || group.DistinctPDs != 1 || group.Requested != 1 || group.Actual != 1 || row.Mode != mode {
					t.Fatal("wrong new group accounting", row, group)
				}
			}
			if stage == "after freeze before commit" {
				observed = cutoff.AddDate(0, 0, 7).Add(time.Minute)
				next, nextFence := establish(cutoff.AddDate(0, 0, 7))
				if n, err := store.FreezeRun(ctx, next.ID, "pool-worker", nextFence); err != nil || n != 1 {
					t.Fatal("changed source not isolated to next batch", n, err)
				}
				if err := store.SampleRun(ctx, next.ID, "pool-worker", nextFence); err != nil {
					t.Fatal(err)
				}
				var final []decision
				if err := tx.Table("product_acceptance_selections").Where("run_id=?", next.ID).Find(&final).Error; err != nil {
					t.Fatal(err)
				}
				if len(final) != 2 {
					t.Fatal("missing next-week role decisions", len(final))
				}
				for _, row := range final {
					var g Group
					if err := json.Unmarshal(row.GroupCounts, &g); err != nil {
						t.Fatal(err)
					}
					if row.RequirementID != changed || row.Mode != "mandatory" || g.Business != finalBusiness || g.Grade != 4 || g.Population != 1 || g.Percent != 100 {
						t.Fatal("wrong next-week pool", row, g)
					}
				}
			}
		})
	}
}

// Exercise a durable snapshotting batch after a failed freeze transaction.
// A fresh Store must read cutoff history, not rebuild from current candidates.
func TestSnapshottingRecoveryReadsOriginalCutoffPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance accounting fixture")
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
	var safe bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_accounting_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&safe).Error; err != nil || !safe {
		t.Fatal("dedicated accounting fixture required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	ctx := context.Background()
	store := NewStore(tx)
	cutoff := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-24 * time.Hour)
	store.now = func() time.Time { return observed }
	healthy, _ := seedManagementCandidate(t, tx, store)
	changed, _ := seedManagementCandidate(t, tx, store)
	input := EstablishRunInput{Environment: "snapshot-recovery-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: cutoff, ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`), Seed: 619}
	run, created, err := store.EstablishRun(ctx, input)
	if err != nil || !created {
		t.Fatal(run, created, err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "snapshot-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE FUNCTION acceptance_snapshot_recovery_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'owned snapshot freeze failure'; END $$`)
	exec(`CREATE TRIGGER acceptance_snapshot_recovery_failure BEFORE INSERT ON product_acceptance_run_candidates FOR EACH ROW EXECUTE FUNCTION acceptance_snapshot_recovery_failure()`)
	if _, err := store.FreezeRun(ctx, run.ID, "snapshot-worker", lease.FencingToken); err == nil || !strings.Contains(err.Error(), "owned snapshot freeze failure") {
		t.Fatal("freeze failure was not surfaced", err)
	}
	exec(`DROP TRIGGER acceptance_snapshot_recovery_failure ON product_acceptance_run_candidates`)
	var retained Run
	if err := tx.Take(&retained, "id=?", run.ID).Error; err != nil || retained.State != "snapshotting" || retained.CandidateSnapshotComplete {
		t.Fatal("freeze failure damaged durable run", retained, err)
	}
	for _, table := range []string{"product_acceptance_run_candidates", "product_acceptance_claims", "product_acceptance_selections"} {
		var n int64
		if err := tx.Table(table).Where("run_id=?", run.ID).Count(&n).Error; err != nil || n != 0 {
			t.Fatal("freeze failure escaped rollback", table, n, err)
		}
	}
	observed = cutoff.Add(3 * 24 * time.Hour)
	exec(`UPDATE requirements SET title='edited after cutoff' WHERE id=?`, healthy)
	exec(`UPDATE requirements SET info_review_complexity='L4' WHERE id=?`, changed)
	for _, id := range []string{healthy, changed} {
		if f, err := store.RefreshRequirement(ctx, id, observed, SourceOptions{Schedule: "17:00"}); err != nil || f.State != "eligible" {
			t.Fatal(f, err)
		}
	}
	late, _ := seedManagementCandidate(t, tx, store)
	recovered := NewStore(tx)
	recovered.now = func() time.Time { return observed }
	n, err := recovered.FreezeRun(ctx, run.ID, "snapshot-worker", lease.FencingToken)
	if err != nil || n != 1 {
		t.Fatal("recovered pool must use cutoff history plus current qualification", n, err)
	}
	var row RunCandidate
	if err := tx.Where("run_id=?", run.ID).Take(&row).Error; err != nil || row.RequirementID != healthy {
		t.Fatal("wrong recovered candidate", row, err)
	}
	var facts CandidateFacts
	if err := json.Unmarshal(row.Facts, &facts); err != nil || facts.Title != "managed source" || facts.Grade != 3 {
		t.Fatal("current display/grade replaced historical facts", facts, err)
	}
	latest, err := recovered.previousCandidate(ctx, healthy)
	if err != nil || latest.Title != "edited after cutoff" {
		t.Fatal("test did not change current candidate", latest, err)
	}
	if err := recovered.SampleRun(ctx, run.ID, "snapshot-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	var decisions []SelectionRecord
	if err := tx.Where("run_id=?", run.ID).Find(&decisions).Error; err != nil || len(decisions) != 2 {
		t.Fatal("missing recovered role decisions", decisions, err)
	}
	for _, d := range decisions {
		if d.RequirementID != healthy {
			t.Fatal("late or changed candidate entered original batch", d)
		}
	}
	var excluded int64
	if err := tx.Table("product_acceptance_claims").Where("run_id=? AND requirement_id IN ?", run.ID, []string{changed, late}).Count(&excluded).Error; err != nil || excluded != 0 {
		t.Fatal("late or changed candidate consumed claim", excluded, err)
	}
	if err := tx.Take(&retained, "id=?", run.ID).Error; err != nil {
		t.Fatal(err)
	}
	if retained.ID != run.ID || !retained.CutoffAt.Equal(run.CutoffAt) || !reflect.DeepEqual(retained.ConfigSnapshot, run.ConfigSnapshot) || !reflect.DeepEqual(retained.RandomState, run.RandomState) || retained.ConfigFingerprint != run.ConfigFingerprint || retained.AlgorithmVersion != run.AlgorithmVersion {
		t.Fatal("snapshot recovery rewrote original batch inputs", retained)
	}
}
