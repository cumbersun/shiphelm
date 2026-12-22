package logic

import (
	"context"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Only the wall-clock origin is shifted. The coordinator's actual timers,
// two-second configuration polling, bootstrap, observation and SQL batch
// establishment execute unchanged. The future first week excludes old fixture
// candidates, so no Mission or external notification is created.
func TestAcceptanceCoordinatorTimerAndHotUpdatePostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_COORDINATOR_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated coordinator fixture")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var safe bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_coordinator_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&safe).Error; err != nil || !safe {
		t.Fatal("dedicated coordinator fixture required", err)
	}
	var pmo string
	if err := db.Raw(`SELECT id FROM users WHERE user_key='pmo-key'`).Scan(&pmo).Error; err != nil || pmo == "" {
		t.Fatal("PMO fixture missing", err)
	}
	for _, scenario := range []struct {
		name, replacement string
		atOffset          time.Duration
		startupOffset     time.Duration
		priorObservation  bool
	}{
		{name: "timer establishes batch"},
		{name: "late startup without observed plan", startupOffset: 2 * time.Minute},
		{name: "late startup preserves missed plan", startupOffset: 2 * time.Minute, priorObservation: true},
		{name: "Monday restart preserves missed plan", startupOffset: 3 * 24 * time.Hour, priorObservation: true},
		{name: "hot update cancels old occurrence", replacement: "18:00", atOffset: time.Hour},
		{name: "past schedule waits until next week", replacement: "16:00", atOffset: 7*24*time.Hour - time.Hour},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			environment := "coordinator-" + uuid.NewString()
			cfg := config.Config{}
			cfg.Mode = environment
			cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
			cfg.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{Enabled: true, InitialWeekStart: "2027-11-01", Schedule: "17:00", PMOUserID: pmo}
			service := &svc.ServiceContext{DefaultDB: db, Config: cfg}
			service.SetLiveConfig(&cfg)
			started := time.Now()
			scheduled := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
			offset := -4 * time.Second
			if scenario.startupOffset != 0 {
				offset = scenario.startupOffset
			}
			now := func() time.Time { return scheduled.Add(offset).Add(time.Since(started)) }
			if scenario.priorObservation {
				_, _, fingerprint, err := acceptanceWorkerConfiguration(&cfg)
				if err != nil {
					t.Fatal(err)
				}
				observed := scheduled.Add(-time.Hour)
				_, err = productacceptance.NewStore(db).ObserveSchedulePlan(context.Background(), productacceptance.ScheduleObservationInput{
					ID: uuid.NewString(), Environment: environment, PolicyKey: acceptancePolicyKey, InitialWeekStart: "2027-11-01",
					ConfigFingerprint: fingerprint, ConfigurationKnown: true, Enabled: true, ScheduledAt: scheduled, ObservedAt: observed, Now: observed,
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { defer close(done); runProductAcceptanceWorkerWithClock(ctx, service, now) }()
			defer func() {
				cancel()
				select {
				case <-done:
				case <-time.After(3 * time.Second):
					t.Error("coordinator did not stop")
				}
			}()
			wait := func(label string, condition func() bool) {
				t.Helper()
				deadline := time.Now().Add(10 * time.Second)
				for !condition() {
					if time.Now().After(deadline) {
						t.Fatal(label)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			var beforeMissions int64
			if err := db.Table("missions").Count(&beforeMissions).Error; err != nil {
				t.Fatal(err)
			}
			if scenario.startupOffset != 0 {
				next := scheduled.AddDate(0, 0, 7)
				wait("late startup did not finish bootstrap and arm next Friday", func() bool {
					var count int64
					if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND state='armed' AND scheduled_at=?", environment, next).Count(&count).Error; err != nil {
						t.Fatal(err)
					}
					return count >= 2
				})
				assertLate := func() {
					t.Helper()
					var runs, missions, oldArmed, missed int64
					if err := db.Table("product_acceptance_runs").Where("environment=?", environment).Count(&runs).Error; err != nil {
						t.Fatal(err)
					}
					if err := db.Table("missions").Count(&missions).Error; err != nil {
						t.Fatal(err)
					}
					if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND scheduled_at=? AND state='armed'", environment, scheduled).Count(&oldArmed).Error; err != nil {
						t.Fatal(err)
					}
					if err := db.Table("product_acceptance_missed_schedules").Where("environment=?", environment).Count(&missed).Error; err != nil {
						t.Fatal(err)
					}
					expected := int64(0)
					if scenario.priorObservation {
						expected = 1
					}
					if runs != 0 || missions != beforeMissions || oldArmed != 0 || missed != expected {
						t.Fatalf("late restart caught up or lost durable diagnosis: runs=%d missions=%d baseline=%d oldArmed=%d missed=%d want=%d", runs, missions, beforeMissions, oldArmed, missed, expected)
					}
				}
				if scenario.priorObservation {
					var diagnosis productacceptance.MissedSchedule
					if err := db.Where("environment=?", environment).Take(&diagnosis).Error; err != nil {
						t.Fatal(err)
					}
					if diagnosis.State != "pending" || diagnosis.PolicyKey != acceptancePolicyKey || diagnosis.ReasonCode != "unobserved_plan" || !diagnosis.ScheduledAt.Equal(scheduled) || diagnosis.DetectedAt.Before(scheduled.Add(scenario.startupOffset)) || diagnosis.HandledAt != nil {
						t.Fatalf("missed occurrence lost manual-only scope: %+v", diagnosis)
					}
					var observation productacceptance.ScheduleObservation
					if err := db.Where("environment=? AND scheduled_at=?", environment, scheduled).Take(&observation).Error; err != nil {
						t.Fatal(err)
					}
					if observation.State != "missed" || observation.MissedScheduleID == nil || *observation.MissedScheduleID != diagnosis.ID || observation.RunID != nil {
						t.Fatalf("missed plan lost diagnosis link: %+v", observation)
					}
				}
				assertLate()
				// Cross an actual coordinator configuration poll and check again.
				time.Sleep(2200 * time.Millisecond)
				assertLate()
				return
			}
			wait("coordinator did not arm original occurrence", func() bool {
				var count, revisions int64
				if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND state='armed' AND scheduled_at=?", environment, scheduled).Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND scheduled_at=?", environment, scheduled).Count(&revisions).Error; err != nil {
					t.Fatal(err)
				}
				// The first observation precedes bootstrap readiness. The second
				// observation is the ready plan that actually arms the coordinator's timer.
				return count >= 2 && revisions >= 2
			})
			if scenario.replacement != "" {
				next := cfg
				next.ProductAcceptanceReview.Schedule = scenario.replacement
				service.SetLiveConfig(&next)
				wait("hot update did not arm replacement", func() bool {
					var count int64
					if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND state='armed' AND scheduled_at=?", environment, scheduled.Add(scenario.atOffset)).Count(&count).Error; err != nil {
						t.Fatal(err)
					}
					return count == 1
				})
				var immediateRuns int64
				if err := db.Table("product_acceptance_runs").Where("environment=?", environment).Count(&immediateRuns).Error; err != nil || immediateRuns != 0 {
					t.Fatalf("schedule change caught up immediately: runs=%d err=%v", immediateRuns, err)
				}
				if remaining := time.Until(started.Add(4100 * time.Millisecond)); remaining > 0 {
					timer := time.NewTimer(remaining)
					select {
					case <-timer.C:
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
					timer.Stop()
				}
				var runs, oldArmed int64
				if err := db.Table("product_acceptance_runs").Where("environment=?", environment).Count(&runs).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Table("product_acceptance_schedule_observations").Where("environment=? AND scheduled_at=? AND state='armed'", environment, scheduled).Count(&oldArmed).Error; err != nil {
					t.Fatal(err)
				}
				if runs != 0 || oldArmed != 0 {
					t.Fatalf("old timer created a batch or remained armed: runs=%d armed=%d", runs, oldArmed)
				}
			} else {
				wait("actual timer did not complete empty batch", func() bool {
					var count int64
					if err := db.Table("product_acceptance_runs").Where("environment=? AND state='completed' AND scheduled_at=?", environment, scheduled).Count(&count).Error; err != nil {
						t.Fatal(err)
					}
					return count == 1
				})
				var runs, selections int64
				if err := db.Table("product_acceptance_runs").Where("environment=?", environment).Count(&runs).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Table("product_acceptance_selections").Where("run_id IN (SELECT id FROM product_acceptance_runs WHERE environment=?)", environment).Count(&selections).Error; err != nil {
					t.Fatal(err)
				}
				if runs != 1 || selections != 0 {
					t.Fatalf("occurrence not exactly once/empty: runs=%d selections=%d", runs, selections)
				}
			}
			var afterMissions int64
			if err := db.Table("missions").Count(&afterMissions).Error; err != nil || afterMissions != beforeMissions {
				t.Fatalf("empty coordinator test created a Mission: %d -> %d err=%v", beforeMissions, afterMissions, err)
			}
		})
	}
}
