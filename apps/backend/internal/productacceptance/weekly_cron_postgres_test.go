package productacceptance

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestWeeklyCronBatchIdentityAndDedupPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	ctx := context.Background()
	store := NewStore(tx)
	cutoff := time.Date(2026, 11, 8, 0, 0, 0, 0, shanghai())
	store.now = func() time.Time { return cutoff }
	req, _ := seedManagementCandidate(t, tx, store)
	input := EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + "cron", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: withFixtureSpaces(t, tx, json.RawMessage(`{"Schedule":"0 0 * * 0","WeeklyPool":true}`)), Seed: 7}
	run, created, err := store.EstablishPreparedRun(ctx, input, "cron", time.Minute, nil)
	if err != nil || !created || run.WeekStart.Format("2006-01-02") != "2026-11-02" || !run.CutoffAt.Equal(cutoff) {
		t.Fatal(run, created, err)
	}
	if err := store.SampleRun(ctx, run.ID, "cron", run.FencingToken); err != nil {
		t.Fatal(err)
	}
	replay := input
	replay.ScheduledAt = cutoff.UTC()
	replay.ConfigSnapshot = withFixtureSpaces(t, tx, json.RawMessage(`{"Schedule":"0 0 * * 0","WeeklyPool":true,"Enabled":false}`))
	replay.Seed = 99
	again, created, err := store.EstablishRun(ctx, replay)
	if err != nil || created || again.ID != run.ID || !again.ScheduledAt.Equal(cutoff) || string(again.ConfigSnapshot) != string(run.ConfigSnapshot) || string(again.RandomState) != string(run.RandomState) {
		t.Fatal("same occurrence changed original batch", again, created, err)
	}
	// A later Monday config creates a new week, preserving prior participation.
	// The fresh requirement completes after the previous Sunday cutoff.
	cutoff = time.Date(2026, 11, 9, 18, 30, 0, 0, shanghai())
	fresh, _ := seedManagementCandidate(t, tx, store)
	input.ScheduledAt = cutoff
	input.ConfigSnapshot = withFixtureSpaces(t, tx, json.RawMessage(`{"Schedule":"30 18 * * 1","WeeklyPool":true}`))
	next, created, err := store.EstablishPreparedRun(ctx, input, "cron-next", time.Minute, nil)
	if err != nil || !created || next.ID == run.ID || next.WeekStart.Format("2006-01-02") != "2026-11-09" {
		t.Fatal(next, created, err)
	}
	var pool []RunCandidate
	if err := tx.Where("run_id=?", next.ID).Find(&pool).Error; err != nil || len(pool) != 1 || pool[0].RequirementID != fresh {
		t.Fatal("missed new requirement or included prior participant", pool, err)
	}
	var claims int64
	if err := tx.Table("product_acceptance_claims").Where("requirement_id=? AND run_id=? AND state='committed'", req, run.ID).Count(&claims).Error; err != nil || claims != 1 {
		t.Fatal("lost prior draw claim", claims, err)
	}
	// Shanghai Monday midnight is Sunday UTC, but belongs to the new week.
	midnight := EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + "cron-midnight", InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 1, 16, 0, 0, 0, time.UTC), ConfigSnapshot: json.RawMessage(`{"Schedule":"0 0 * * 1"}`), Seed: 11}
	row, created, err := store.EstablishRun(ctx, midnight)
	if err != nil || !created || row.WeekStart.Format("2006-01-02") != "2026-11-02" {
		t.Fatal("midnight week incorrect", row, created, err)
	}
}
