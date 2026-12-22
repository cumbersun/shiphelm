package productacceptance

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Check denominator isolation from real PD sources, rather than supplying the
// sampler with a pre-filtered candidate list. All fixture writes roll back.
func TestCandidateIsolationAndRepairAccountingPostgres(t *testing.T) {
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
	opts := SourceOptions{Schedule: "17:00"}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	business := uuid.NewString()
	exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
	ids, pds := []string{}, []string{}
	for i := 0; i < 10; i++ {
		id, pd := seedManagementCandidate(t, tx, store)
		ids, pds = append(ids, id), append(pds, pd)
		exec(`UPDATE requirements SET lead_business_id=?,info_review_complexity='L2' WHERE id=?`, business, id)
		exec(`INSERT INTO space_business(space_id,business_id) SELECT p.space_id,? FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id=?`, business, id)
		facts, err := store.RefreshRequirement(ctx, id, observed, opts)
		if err != nil || facts.State != "eligible" {
			t.Fatal("valid source", facts, err)
		}
	}
	// Two different identity failures must both be removed from the denominator.
	exec(`UPDATE requirement_participants SET is_primary=false WHERE requirement_id=?`, ids[8])
	exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type)
        SELECT ?,?, ?,role_id,true,'PARTICIPANT' FROM requirement_participants WHERE requirement_id=? LIMIT 1`, uuid.NewString(), ids[9], pds[0], ids[9])
	observed = cutoff.Add(-time.Hour)
	for i, reason := range []string{"primary_pd_missing", "primary_pd_ambiguous"} {
		facts, err := store.RefreshRequirement(ctx, ids[8+i], observed, opts)
		if err != nil || facts.State != "quarantined" || facts.Reason != reason {
			t.Fatal("identity isolation", facts, err)
		}
	}
	establish := func(at time.Time) (Run, int64) {
		t.Helper()
		run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "accounting", PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: at, ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`), Seed: 17})
		if err != nil {
			t.Fatal(err)
		}
		lease, err := store.AcquireRunLease(ctx, run.ID, "accounting-worker", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return run, lease.FencingToken
	}
	run, fence := establish(cutoff)
	observed = cutoff.Add(time.Minute)
	if n, err := store.FreezeRun(ctx, run.ID, "accounting-worker", fence); err != nil || n != 8 {
		t.Fatal("effective pool must contain eight", n, err)
	}
	// Repair occurs after freezing. Both original completion times predate cutoff.
	exec(`UPDATE requirement_participants SET is_primary=true WHERE requirement_id=?`, ids[8])
	exec(`DELETE FROM requirement_participants WHERE requirement_id=? AND user_id=?`, ids[9], pds[0])
	for _, id := range ids[8:] {
		facts, err := store.RefreshRequirement(ctx, id, observed, opts)
		if err != nil || facts.State != "eligible" || facts.EligibleFromRunDate != "2027-11-12" {
			t.Fatal("repair must advance eligibility", facts, err)
		}
	}
	if err := store.SampleRun(ctx, run.ID, "accounting-worker", fence); err != nil {
		t.Fatal(err)
	}
	type decision struct {
		RequirementID string
		Role          Role
		Mode          string
		GroupCounts   json.RawMessage
	}
	var decisions []decision
	if err := tx.Table("product_acceptance_selections").Where("run_id=?", run.ID).Order("role,requirement_id").Find(&decisions).Error; err != nil {
		t.Fatal(err)
	}
	if len(decisions) != 16 {
		t.Fatal("two decisions per effective candidate required", len(decisions))
	}
	selected := map[Role]int{}
	for _, d := range decisions {
		var g Group
		if err := json.Unmarshal(d.GroupCounts, &g); err != nil {
			t.Fatal(err)
		}
		if d.RequirementID == ids[8] || d.RequirementID == ids[9] || g.Population != 8 || g.DistinctPDs != 8 || g.Requested != 2 || g.Capacity != 2 || g.Actual != 2 || g.PDShortfall != 0 || g.SharedPDShortfall != 0 {
			t.Fatal("invalid frozen denominator", d, g)
		}
		if d.Mode == "random" {
			selected[d.Role]++
		}
	}
	if selected[Owner] != 2 || selected[Leader] != 2 {
		t.Fatal("role draw counts", selected)
	}
	var claims int64
	if err := tx.Table("product_acceptance_claims").Where("requirement_id IN ?", ids[8:]).Count(&claims).Error; err != nil || claims != 0 {
		t.Fatal("repaired sources consumed old participation", claims, err)
	}
	observed = cutoff.AddDate(0, 0, 7).Add(time.Minute)
	next, nextFence := establish(cutoff.AddDate(0, 0, 7))
	if n, err := store.FreezeRun(ctx, next.ID, "accounting-worker", nextFence); err != nil || n != 2 {
		t.Fatal("only two repaired sources enter next week", n, err)
	}
	if err := store.SampleRun(ctx, next.ID, "accounting-worker", nextFence); err != nil {
		t.Fatal(err)
	}
	var nextIDs []string
	if err := tx.Table("product_acceptance_run_candidates").Where("run_id=?", next.ID).Order("requirement_id").Pluck("requirement_id", &nextIDs).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range nextIDs {
		if id != ids[8] && id != ids[9] {
			t.Fatal("previous participant redrawn", id)
		}
	}
	if err := tx.Table("product_acceptance_claims").Where("requirement_id IN ? AND state='committed'", ids).Count(&claims).Error; err != nil || claims != 10 {
		t.Fatal("one formal participation per source", claims, err)
	}
	// Another replay cannot alter either batch's frozen accounting.
	if err := store.SampleRun(ctx, run.ID, "accounting-worker", fence); err != nil {
		t.Fatal(err)
	}
	var after []decision
	if err := tx.Table("product_acceptance_selections").Where("run_id=?", run.ID).Order("role,requirement_id").Find(&after).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decisions, after) {
		t.Fatal("old batch changed decisions or accounting after repair")
	}
	for _, tc := range []struct {
		name  string
		grade any
	}{{"missing", nil}, {"empty", ""}, {"below range", "L0"}, {"above range", "L5"}, {"malformed", "ungraded"}} {
		t.Run("invalid grade "+tc.name, func(t *testing.T) {
			id, _ := seedManagementCandidate(t, tx, store)
			exec(`UPDATE requirements SET info_review_complexity=? WHERE id=?`, tc.grade, id)
			facts, err := store.RefreshRequirement(ctx, id, observed, opts)
			if err != nil || facts.State != "quarantined" || facts.Reason != "grade_invalid" {
				t.Fatal("invalid grade treated as excluded or random loss", facts, err)
			}
			var n int64
			if err := tx.Table("product_acceptance_claims").Where("requirement_id=?", id).Count(&n).Error; err != nil || n != 0 {
				t.Fatal("invalid grade consumed participation", n, err)
			}
		})
	}

}
