package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"reflect"
	"testing"
	"time"
)

func testBatchFreezeAndSampling(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	cutoff := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "batch-tests", PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: json.RawMessage(`{}`), Seed: 777})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "batch-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	business, pd := uuid.NewString(), uuid.NewString()
	var ids []string
	for i := 0; i < 6; i++ {
		id := uuid.NewString()
		ids = append(ids, id)
		grade := 2
		if i == 5 {
			grade = 4
		}
		facts := CandidateFacts{FrozenFacts: FrozenFacts{RequirementID: id, RequirementNo: "REQ-BATCH", Title: "source", SpaceID: uuid.NewString(), BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}}, Revision: 1, Grade: grade, State: "eligible", PDCompletedAt: cutoff.Add(-24 * time.Hour), EligibleFromRunDate: "2026-11-06", SourceTaskIDs: []string{uuid.NewString()}}
		if err := store.Transaction(ctx, func(tx *Store) error { return tx.persistCandidate(ctx, facts, cutoff.Add(-23*time.Hour)) }); err != nil {
			t.Fatal(err)
		}
	}
	count, err := store.FreezeRun(ctx, run.ID, "batch-worker", lease.FencingToken)
	if err != nil || count != 6 {
		t.Fatalf("freeze %d %v", count, err)
	}
	// Manual arrangement cannot steal a reserved random candidate.
	var claim Claim
	var won bool
	err = store.Transaction(ctx, func(tx *Store) error {
		var e error
		claim, won, e = tx.Claim(ctx, Claim{RequirementID: ids[0], Source: "manual", State: "committed"})
		return e
	})
	if err != nil || won || claim.RunID == nil || *claim.RunID != run.ID {
		t.Fatalf("reserved candidate stolen %+v %v", claim, err)
	}
	// A rename changes source history but not eligibility, so it cannot remove
	// an otherwise valid requirement from the sampling denominator.
	facts, err := store.previousCandidate(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	facts.Title = "renamed"
	facts.Revision++
	if err := store.Transaction(ctx, func(tx *Store) error { return tx.persistCandidate(ctx, *facts, cutoff.Add(time.Second)) }); err != nil {
		t.Fatal(err)
	}
	if err := store.SampleRun(ctx, run.ID, "batch-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	var selections, committed, randoms, mandatory int64
	db.Table("product_acceptance_selections").Where("run_id=?", run.ID).Count(&selections)
	db.Table("product_acceptance_claims").Where("run_id=? AND state='committed'", run.ID).Count(&committed)
	db.Table("product_acceptance_selections").Where("run_id=? AND mode='random'", run.ID).Count(&randoms)
	db.Table("product_acceptance_selections").Where("run_id=? AND mode='mandatory'", run.ID).Count(&mandatory)
	if selections != 12 || committed != 6 || randoms != 2 || mandatory != 2 {
		t.Fatalf("incomplete role decisions selections=%d claims=%d random=%d mandatory=%d", selections, committed, randoms, mandatory)
	}
	type decision struct {
		RequirementID string
		Role          Role
		Mode          string
		GroupCounts   json.RawMessage
	}
	var beforeRetry []decision
	if err := db.Table("product_acceptance_selections").Where("run_id=?", run.ID).Order("role,requirement_id").Find(&beforeRetry).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range beforeRetry {
		var group Group
		if err := json.Unmarshal(row.GroupCounts, &group); err != nil {
			t.Fatal(err)
		}
		want := Group{Business: business, Grade: 2, Percent: 20, Population: 5, DistinctPDs: 1, Requested: 1, Capacity: 1, Actual: 1}
		if row.Role == Owner {
			want.Percent = 30
			want.Requested = 2
			want.PDShortfall = 1
		}
		if group.Grade == 4 {
			want = Group{Business: business, Grade: 4, Percent: 100, Mandatory: true, Population: 1, DistinctPDs: 1, Requested: 1, Capacity: 1, Actual: 1}
		}
		if group != want {
			t.Fatalf("persisted role denominator/quota/shortfall wrong: role=%s got=%+v want=%+v", row.Role, group, want)
		}
	}
	if err := store.SampleRun(ctx, run.ID, "batch-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	var afterRetry []decision
	if err := db.Table("product_acceptance_selections").Where("run_id=?", run.ID).Order("role,requirement_id").Find(&afterRetry).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeRetry, afterRetry) {
		t.Fatal("sampling retry rewrote persisted decisions or accounting")
	}
	var after int64
	db.Table("product_acceptance_selections").Where("run_id=?", run.ID).Count(&after)
	if after != selections {
		t.Fatal("sampling retry duplicated decisions")
	}
	next, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "batch-tests", PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff.AddDate(0, 0, 7), ConfigSnapshot: json.RawMessage(`{}`), Seed: 999})
	if err != nil {
		t.Fatal(err)
	}
	nextLease, err := store.AcquireRunLease(ctx, next.ID, "batch-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	nextCount, err := store.FreezeRun(ctx, next.ID, "batch-worker", nextLease.FencingToken)
	if err != nil {
		t.Fatal(err)
	}
	// Other earlier fixture candidates may be ready in this later week, but all
	// six formally sampled requirements must remain permanently excluded.
	_ = nextCount
	var repeated int64
	db.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id IN ?", next.ID, ids).Count(&repeated)
	if repeated != 0 {
		t.Fatal("cross-week resampling")
	}
	// Reopening before formal commit invalidates the old calculation and clears
	// the entire reservation snapshot so quotas are recomputed consistently.
	testStaleBatchSnapshot(t, db, store, cutoff)
	testFutureClockChangeCutoff(t, db, store, cutoff)
}
func testStaleBatchSnapshot(t *testing.T, db *gorm.DB, store *Store, cutoff time.Time) {
	ctx := context.Background()
	id := uuid.NewString()
	facts := CandidateFacts{FrozenFacts: FrozenFacts{RequirementID: id, RequirementNo: "REQ-ST", Title: "source", SpaceID: uuid.NewString(), BusinessID: uuid.NewString(), ExecutionPDID: uuid.NewString(), SnapshotIDs: []string{uuid.NewString()}}, Revision: 1, Grade: 3, State: "eligible", PDCompletedAt: cutoff.Add(-time.Hour), EligibleFromRunDate: "2026-11-06"}
	if err := store.Transaction(ctx, func(tx *Store) error { return tx.persistCandidate(ctx, facts, cutoff.Add(-time.Minute)) }); err != nil {
		t.Fatal(err)
	}
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "stale-tests", PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: json.RawMessage(`{}`), Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.FreezeRun(ctx, run.ID, "worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	facts.State = "paused"
	facts.Reason = "test_pd_tasks_incomplete"
	facts.Revision++
	if err := store.Transaction(ctx, func(tx *Store) error { return tx.persistCandidate(ctx, facts, cutoff.Add(time.Second)) }); err != nil {
		t.Fatal(err)
	}
	if err := store.SampleRun(ctx, run.ID, "worker", lease.FencingToken); !errors.Is(err, ErrStaleCandidate) {
		t.Fatalf("stale candidate committed: %v", err)
	}
	var reserved int64
	db.Table("product_acceptance_claims").Where("run_id=?", run.ID).Count(&reserved)
	if reserved != 0 {
		t.Fatal("stale snapshot reservation not released")
	}
	count, err := store.FreezeRun(ctx, run.ID, "worker", lease.FencingToken)
	if err != nil || count != 0 {
		t.Fatalf("reopened candidate reentered cutoff snapshot %d %v", count, err)
	}
}

// The forecast date written under an earlier schedule must not override a
// future schedule's authoritative cutoff when no batch had been established.
func testFutureClockChangeCutoff(t *testing.T, db *gorm.DB, store *Store, oldCutoff time.Time) {
	ctx := context.Background()
	eligible, old, l1 := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, item := range []struct {
		id        string
		grade     int
		completed time.Time
	}{{eligible, 2, oldCutoff.Add(10 * time.Minute)}, {old, 2, oldCutoff.AddDate(0, 0, -7)}, {l1, 1, oldCutoff.Add(-time.Hour)}} {
		facts := CandidateFacts{FrozenFacts: FrozenFacts{RequirementID: item.id, RequirementNo: "REQ-CLOCK", Title: "clock", BusinessID: uuid.NewString(), SpaceID: uuid.NewString(), ExecutionPDID: uuid.NewString(), SnapshotIDs: []string{uuid.NewString()}}, Revision: 1, Grade: item.grade, State: "eligible", PDCompletedAt: item.completed, EligibleFromRunDate: "2026-11-13"}
		if err := store.Transaction(ctx, func(tx *Store) error { return tx.persistCandidate(ctx, facts, oldCutoff.Add(15*time.Minute)) }); err != nil {
			t.Fatal(err)
		}
	}
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "clock-tests", PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: oldCutoff.Add(time.Hour), ConfigSnapshot: json.RawMessage(`{"Schedule":"18:00"}`), Seed: 3})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "clock-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.FreezeRun(ctx, run.ID, "clock-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	var included, excluded int64
	if err := db.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", run.ID, eligible).Count(&included).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("product_acceptance_claims").Where("requirement_id IN ?", []string{old, l1}).Count(&excluded).Error; err != nil {
		t.Fatal(err)
	}
	if included != 1 || excluded != 0 {
		t.Fatalf("cutoff or first-week/grade scope wrong: included=%d excluded=%d", included, excluded)
	}
}
