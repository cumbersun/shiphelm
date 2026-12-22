package repo

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestReadAbeeDailyManualJobIsScopedToTestAppAndChat(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadAbeeDailyManualJob(context.Background(), db, "prod", "app", "oc_chat", "qc-run"); err == nil {
		t.Fatal("production lookup accepted")
	}
	now := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT id::text AS id.*FROM lark_abee_daily_summary_jobs.*WHERE environment = \$1 AND app_id = \$2 AND chat_id = \$3 AND run_kind = 'debug' AND debug_run_id = \$4`).
		WithArgs("test", "app", "oc_chat", "qc-run").WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "app_id", "chat_id", "local_date", "run_kind", "debug_run_id", "window_start", "window_end", "status", "phase", "attempt_count", "last_error_code", "no_publish_reason"}).
		AddRow("job-1", "test", "app", "oc_chat", now, "debug", "qc-run", now, now.Add(time.Minute), "PENDING", "PENDING", 0, "", ""))
	job, found, err := ReadAbeeDailyManualJob(context.Background(), db, "test", "app", "oc_chat", "qc-run")
	if err != nil || !found || job.ID != "job-1" {
		t.Fatalf("job=%+v found=%t err=%v", job, found, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
