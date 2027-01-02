package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSchedulingBackfillDisabledInOSSProfileDoesNotStartOrQuery(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}

	sc := &svc.ServiceContext{
		Config:    config.Config{Profile: config.ProfileOSS},
		DefaultDB: gormDB,
	}

	ctx, cancel := context.WithCancel(context.Background())
	StartSchedulingBackfillWorker(ctx, sc)
	time.Sleep(50 * time.Millisecond)
	cancel()

	api := NewLifecycleAPILogic(context.Background(), sc)
	worked, err := api.stepSchedulingJob()
	if worked || err != nil {
		t.Fatalf("stepSchedulingJob in OSS profile = (%v, %v), want (false, nil)", worked, err)
	}
	if _, err := api.CreateSchedulingJob("preview", "key-1", "admin-1"); !errors.Is(err, ErrSchedulingBackfillDisabled) {
		t.Fatalf("CreateSchedulingJob in OSS profile err=%v, want ErrSchedulingBackfillDisabled", err)
	}
	if _, err := api.SchedulingJob(uuid.NewString()); !errors.Is(err, ErrSchedulingBackfillDisabled) {
		t.Fatalf("SchedulingJob in OSS profile err=%v, want ErrSchedulingBackfillDisabled", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("OSS profile unexpectedly queried database: %v", err)
	}
}

func TestSchedulingBackfillNonOSSStepClaimsAndCompletesJob(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}

	sc := &svc.ServiceContext{
		DefaultDB: gormDB,
	}
	jobID := uuid.NewString()
	now := time.Now().UTC()
	cols := []string{"id", "mode", "status", "scanned", "matched", "tasks", "closed", "failures", "cursor_id", "requested_by", "created_at", "updated_at"}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM requirement_scheduling_backfill_jobs WHERE status IN \('queued','running'\) ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(jobID, "preview", "queued", 0, 0, 0, 0, []byte(`[]`), nil, "admin-1", now, now))
	mock.ExpectQuery(`SELECT id,requirement_no FROM "requirements"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_no"}))
	mock.ExpectExec(`UPDATE "requirement_scheduling_backfill_jobs" SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	api := NewLifecycleAPILogic(context.Background(), sc)
	worked, err := api.stepSchedulingJob()
	if err != nil || !worked {
		t.Fatalf("non-OSS stepSchedulingJob = (%v, %v), want (true, nil)", worked, err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}
