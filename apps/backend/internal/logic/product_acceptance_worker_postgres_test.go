package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestAcceptanceWorkerDisabledRecoversExistingRunPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated product acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated acceptance fixture marker missing")
	}
	environment := "worker-" + uuid.NewString()
	store := productacceptance.NewStore(db)
	run, created, err := store.EstablishRun(context.Background(), productacceptance.EstablishRunInput{Environment: environment, PolicyKey: acceptancePolicyKey, InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC), ConfigSnapshot: json.RawMessage(`{"Enabled":true,"Schedule":"17:00"}`), Seed: 123})
	if err != nil || !created {
		t.Fatalf("establish %+v %v", run, err)
	}
	// This is an already sampled empty batch, left interrupted before its final
	// state transition. The worker must recover it even without new-run settings.
	if err := db.Exec(`UPDATE product_acceptance_runs SET state='sampled',candidate_snapshot_complete=true,reviewer_roster='{}'::jsonb WHERE id=?`, run.ID).Error; err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{Config: config.Config{}, DefaultDB: db}
	service.Config.Mode = environment
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	StartProductAcceptanceWorker(ctx, service)
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("disabled worker did not resume established batch")
		case <-poll.C:
			var state string
			if err := db.Table("product_acceptance_runs").Select("state").Where("id=?", run.ID).Scan(&state).Error; err != nil {
				t.Fatal(err)
			}
			if state == "completed" {
				cancel()
				var count int64
				if err := db.Table("product_acceptance_runs").Where("environment=?", environment).Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				if count != 1 {
					t.Fatal("disabled worker established another batch")
				}
				return
			}
		}
	}
}

func TestAcceptanceWorkerStartupDiagnosesPersistedPlanWhileDisabledPostgres(t *testing.T) {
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
	env := "startup-plan-" + uuid.NewString()
	at, err := productacceptance.NextFriday(time.Now().UTC().AddDate(0, 0, -14), "17:00")
	if err != nil {
		t.Fatal(err)
	}
	initial := at.AddDate(0, 0, -4).Format("2006-01-02")
	row, err := productacceptance.NewStore(db).ObserveSchedulePlan(context.Background(), productacceptance.ScheduleObservationInput{ID: uuid.NewString(), Environment: env, PolicyKey: acceptancePolicyKey, InitialWeekStart: initial, ConfigurationKnown: true, Enabled: true, ConfigFingerprint: "before-shutdown", ScheduledAt: at, ObservedAt: at.Add(-time.Hour), Now: at.Add(-time.Hour)})
	if err != nil || row.State != "armed" {
		t.Fatalf("original plan %+v %v", row, err)
	}
	service := &svc.ServiceContext{DefaultDB: db, Config: config.Config{}}
	service.Config.Mode = env
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); runProductAcceptanceWorker(ctx, service) }()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("startup did not diagnose persisted plan")
		case <-poll.C:
			var count int64
			if err := db.Table("product_acceptance_missed_schedules").Where("environment=? AND policy_key=? AND reason_code='unobserved_plan'", env, acceptancePolicyKey).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if count == 1 {
				cancel()
				select {
				case <-done:
				case <-deadline.C:
					t.Fatal("worker did not stop")
				}
				if err := db.Table("product_acceptance_runs").Where("environment=?", env).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("startup caught up batch: %d %v", count, err)
				}
				var recovered productacceptance.ScheduleObservation
				if err := db.Where("id=?", row.ID).Take(&recovered).Error; err != nil || recovered.State != "missed" {
					t.Fatalf("startup plan %+v %v", recovered, err)
				}
				return
			}
		}
	}
}
