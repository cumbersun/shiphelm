package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func testScheduleObservationRecovery(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	store := NewStore(tx)
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	original := ScheduleObservationInput{ID: uuid.NewString(), Environment: "observation-" + uuid.NewString(), PolicyKey: "weekly-v1", InitialWeekStart: "2026-11-02", ConfigurationKnown: true, Enabled: true, ConfigFingerprint: "config-a", ScheduledAt: at, ObservedAt: at.Add(-time.Hour), Now: at.Add(-time.Hour)}
	first, err := store.ObserveSchedulePlan(ctx, original)
	if err != nil || first.State != "armed" || first.ID != original.ID {
		t.Fatalf("arm %+v %v", first, err)
	}
	// A new process has no past timer and computes a future plan from current
	// configuration. The old persisted plan must still be diagnosed, not caught up.
	restart := original
	restart.ID = uuid.NewString()
	restart.ScheduledAt = at.AddDate(0, 0, 7)
	restart.ObservedAt = at.Add(time.Hour)
	restart.Now = restart.ObservedAt
	next, err := store.ObserveSchedulePlan(ctx, restart)
	if err != nil || next.State != "armed" {
		t.Fatalf("restart %+v %v", next, err)
	}
	var stored ScheduleObservation
	if err := tx.Where("id=?", first.ID).Take(&stored).Error; err != nil || stored.State != "missed" {
		t.Fatalf("missed %+v %v", stored, err)
	}
	var missed MissedSchedule
	if err := tx.Where("environment=?", original.Environment).Take(&missed).Error; err != nil || !missed.ScheduledAt.Equal(at) || missed.ReasonCode != "unobserved_plan" {
		t.Fatalf("private missed %+v %v", missed, err)
	}
	var count int64
	if err := tx.Table("product_acceptance_runs").Where("environment=?", original.Environment).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("restart created batch %d %v", count, err)
	}
	if _, err := store.ObserveSchedulePlan(ctx, restart); err != nil {
		t.Fatal(err)
	}
	if err := tx.Table("product_acceptance_missed_schedules").Where("environment=?", original.Environment).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("duplicate diagnosis %d %v", count, err)
	}
	// Hot changes cancel future observations, including another instance's
	// observation; an old token cannot establish a fresh batch afterwards.
	change := restart
	change.ID = uuid.NewString()
	change.ConfigFingerprint = "config-b"
	change.ObservedAt = restart.Now.Add(time.Minute)
	change.Now = change.ObservedAt
	change.ScheduledAt = restart.ScheduledAt.Add(time.Hour)
	if _, err := store.ObserveSchedulePlan(ctx, change); err != nil {
		t.Fatal(err)
	}
	stored = ScheduleObservation{}
	if err := tx.Where("id=?", next.ID).Take(&stored).Error; err != nil || stored.State != "superseded" {
		t.Fatalf("old future not canceled %+v %v", stored, err)
	}
	// Delayed persistence of an expired in-memory observation must not cancel
	// another instance's newer future intention.
	late := original
	late.ID = uuid.NewString()
	late.ConfigFingerprint = "older-config"
	late.Now = change.Now
	if row, err := store.ObserveSchedulePlan(ctx, late); err != nil || row.State != "missed" {
		t.Fatalf("late persisted observation %+v %v", row, err)
	}
	stored = ScheduleObservation{}
	if err := tx.Where("id=?", change.ID).Take(&stored).Error; err != nil || stored.State != "armed" {
		t.Fatalf("old persistence canceled future config: %+v %v", stored, err)
	}
	deferred := restart
	deferred.ID = uuid.NewString()
	deferred.Now = change.Now
	if row, err := store.ObserveSchedulePlan(ctx, deferred); err != nil || row.State != "superseded" {
		t.Fatalf("older future write won: %+v %v", row, err)
	}
	if err := store.RecordObservedScheduleFailure(ctx, next.ID, "worker_busy", next.ScheduledAt); err != nil {
		t.Fatal(err)
	}
	if err := tx.Table("product_acceptance_missed_schedules").Where("environment=?", original.Environment).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("canceled plan produced a false missed record: %d %v", count, err)
	}
	// Reusing the exact observation ID never resurrects a superseded plan.
	oldRetry := restart
	oldRetry.Now = change.Now
	old, err := store.ObserveSchedulePlan(ctx, oldRetry)
	if err != nil || old.State != "superseded" {
		t.Fatalf("resurrected %+v %v", old, err)
	}
	input := EstablishRunInput{Environment: original.Environment, PolicyKey: original.PolicyKey, InitialWeekStart: "2026-11-02", ScheduledAt: next.ScheduledAt, ConfigSnapshot: json.RawMessage(`{}`), Seed: 3, ScheduleObservationID: next.ID}
	if _, _, err := store.EstablishRun(ctx, input); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("canceled token established batch: %v", err)
	}
	// Returning to the same configuration is a new observation, not an ABA
	// resurrection of its old timer token.
	back := restart
	back.ID = uuid.NewString()
	back.ObservedAt = change.Now.Add(time.Minute)
	back.Now = back.ObservedAt
	active, err := store.ObserveSchedulePlan(ctx, back)
	if err != nil || active.State != "armed" {
		t.Fatalf("config rollback %+v %v", active, err)
	}
	input.ScheduleObservationID = active.ID
	run, created, err := store.EstablishRun(ctx, input)
	if err != nil || !created {
		t.Fatalf("new token %+v %v %v", run, created, err)
	}
	// Once a real batch exists its original data survives disabled scheduling.
	disabled := ScheduleObservationInput{Environment: original.Environment, PolicyKey: original.PolicyKey, ConfigurationKnown: true, Now: active.ScheduledAt.Add(time.Hour)}
	if _, err := store.ObserveSchedulePlan(ctx, disabled); err != nil {
		t.Fatal(err)
	}
	stored = ScheduleObservation{}
	if err := tx.Where("id=?", active.ID).Take(&stored).Error; err != nil || stored.State != "established" {
		t.Fatalf("real batch marked missed %+v %v", stored, err)
	}
	originalRun, created, err := store.EstablishRun(ctx, input)
	if err != nil || created || originalRun.ID != run.ID {
		t.Fatalf("existing run blocked %+v %v %v", originalRun, created, err)
	}
	// A newer disable is durable even if this particular process's prior
	// intent never reached the database. Its delayed retry cannot undo it.
	off := restart
	off.Environment = "off-" + uuid.NewString()
	off.ID = uuid.NewString()
	if _, err := store.ObserveSchedulePlan(ctx, off); err != nil {
		t.Fatal(err)
	}
	stop := ScheduleObservationInput{Environment: off.Environment, PolicyKey: off.PolicyKey, ConfigurationKnown: true, ObservedAt: off.Now.Add(time.Minute), Now: off.Now.Add(time.Minute)}
	if _, err := store.ObserveSchedulePlan(ctx, stop); err != nil {
		t.Fatal(err)
	}
	delayed := off
	delayed.ID = uuid.NewString()
	delayed.Now = stop.Now.Add(time.Minute)
	if row, err := store.ObserveSchedulePlan(ctx, delayed); err != nil || row.State != "superseded" {
		t.Fatalf("old process undid disable: %+v %v", row, err)
	}
	// A disable observed before the deadline can itself wait for a database
	// outage. Processing it after the deadline must not invent a missed run.
	disconnect := original
	disconnect.ID = uuid.NewString()
	disconnect.Environment = "db-disable-" + uuid.NewString()
	if _, err := store.ObserveSchedulePlan(ctx, disconnect); err != nil {
		t.Fatal(err)
	}
	disableBefore := ScheduleObservationInput{Environment: disconnect.Environment, PolicyKey: disconnect.PolicyKey, ConfigurationKnown: true, ObservedAt: disconnect.ScheduledAt.Add(-30 * time.Minute), Now: disconnect.ScheduledAt.Add(time.Hour)}
	if _, err := store.ObserveSchedulePlan(ctx, disableBefore); err != nil {
		t.Fatal(err)
	}
	if err := tx.Table("product_acceptance_missed_schedules").Where("environment=?", disconnect.Environment).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("delayed pre-deadline disable created false miss: %d %v", count, err)
	}
	// Audit identities and terminal resolutions remain immutable in SQL.
	for _, sql := range []string{"UPDATE product_acceptance_schedule_observations SET config_fingerprint='rewrite' WHERE id=?", "UPDATE product_acceptance_schedule_observations SET state='armed',resolved_at=NULL,run_id=NULL WHERE id=?", "DELETE FROM product_acceptance_schedule_observations WHERE id=?"} {
		if err := tx.Transaction(func(check *gorm.DB) error { return check.Exec(sql, active.ID).Error }); err == nil {
			t.Fatalf("observation audit rewrite accepted: %s", sql)
		}
	}
	// First startup after Friday, with no recorded plan, only arms a future
	// occurrence; current config must never invent past observations.
	cold := restart
	cold.Environment = "cold-" + uuid.NewString()
	cold.ID = uuid.NewString()
	if _, err := store.ObserveSchedulePlan(ctx, cold); err != nil {
		t.Fatal(err)
	}
	if err := tx.Table("product_acceptance_missed_schedules").Where("environment=?", cold.Environment).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("fabricated cold-start history %d %v", count, err)
	}
}

func TestScheduleObservationRecoveryReadPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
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
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture missing")
	}
	testScheduleObservationRecovery(t, db)
}

func TestScheduleObservationConcurrentRecoveryPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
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
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	store := NewStore(db)
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	env := "concurrent-plan-" + uuid.NewString()
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			_, err := store.ObserveSchedulePlan(ctx, ScheduleObservationInput{ID: uuid.NewString(), Environment: env, PolicyKey: "weekly-v1", InitialWeekStart: "2026-11-02", ConfigurationKnown: true, Enabled: true, ConfigFingerprint: "shared-live-config", ObservedAt: at.Add(-time.Hour), Now: at.Add(-time.Hour), ScheduledAt: at})
			results <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 8; i++ {
		go func() {
			_, err := store.ObserveSchedulePlan(ctx, ScheduleObservationInput{Environment: env, PolicyKey: "weekly-v1", Now: at.Add(time.Hour)})
			results <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Table("product_acceptance_missed_schedules").Where("environment=?", env).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("concurrent missed receipts: %d %v", count, err)
	}
	if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND state='missed'", env).Count(&count).Error; err != nil || count != 8 {
		t.Fatalf("observation resolution: %d %v", count, err)
	}
	if err := db.Table("product_acceptance_runs").Where("environment=?", env).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("concurrent recovery created batch: %d %v", count, err)
	}
}
