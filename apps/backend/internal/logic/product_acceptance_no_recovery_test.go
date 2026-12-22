package logic

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// With no scheduled occurrence, neither process startup nor the old 15-second
// interval may query persisted batches, even when automatic scheduling is off.
func TestAcceptanceWorkerDoesNotRecoverHistoricalBatches(t *testing.T) {
	for _, tc := range []struct {
		name     string
		duration time.Duration
		enabled  bool
	}{
		{"startup enabled", 200 * time.Millisecond, true},
		{"startup disabled", 200 * time.Millisecond, false},
		{"past old recovery interval", 16 * time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
			if err != nil {
				t.Fatal(err)
			}
			var queries atomic.Int64
			observe := func(*gorm.DB) { queries.Add(1) }
			if err := db.Callback().Query().Before("gorm:query").Register("observe_worker_queries", observe); err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Raw().Before("gorm:raw").Register("observe_worker_raw", observe); err != nil {
				t.Fatal(err)
			}
			cfg := config.Config{}
			cfg.Mode = "test"
			cfg.LarkNotify.BoardBaseURL = "https://codrive.test"
			cfg.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{Enabled: tc.enabled, Schedule: "0 21 * * 6", InitialWeekStart: "2026-11-02", SpaceIDs: []string{"82bc37e3-5f27-43aa-9b42-834bc46c3501"}}
			service := &svc.ServiceContext{DefaultDB: db, Config: cfg}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() {
				defer close(done)
				runProductAcceptanceWorkerWithClock(ctx, service, func() time.Time { return time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC) })
			}()
			defer func() {
				cancel()
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Error("worker did not stop")
				}
			}()
			time.Sleep(tc.duration)
			if n := queries.Load(); n != 0 {
				t.Fatalf("worker automatically accessed historical batches %d times", n)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
