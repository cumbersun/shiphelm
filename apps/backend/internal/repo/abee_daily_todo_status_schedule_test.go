package repo

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeDailyTodoStatusSchedulesFreshReadNearDelivery(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := &abeeDailySummaryJobRepository{db: db, testEnvironment: "test", testAppID: "cli_dev", testChatID: "oc_group", todoStatusSendTime: "08:30"}
	zone := time.FixedZone("UTC+08:00", 8*3600)
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, zone)
	end := start.AddDate(0, 0, 1)
	due := time.Date(2026, 10, 20, 8, 30, 0, 0, zone)
	if got, err := store.todoStatusAvailableAt(end); err != nil || !got.Equal(due) {
		t.Fatalf("claim time=%s err=%v", got, err)
	}
	for _, clock := range []string{"", "bad", "00:00", "24:00"} {
		store.todoStatusSendTime = clock
		got, err := store.todoStatusAvailableAt(end)
		if clock == "" {
			if err != nil || !got.IsZero() {
				t.Fatalf("legacy clock unexpectedly delayed: %s %v", got, err)
			}
		} else if err == nil {
			t.Fatalf("invalid or non-future delivery time %q accepted", clock)
		}
	}
	store.todoStatusSendTime = "08:30"
	mock.ExpectQuery(`(?s)INSERT INTO lark_abee_daily_summary_jobs.*available_at.*RETURNING id::text`).
		WithArgs("test", "cli_dev", "oc_group", "2026-10-19", "debug", "smoke", start.UTC(), end.UTC(), due.UTC()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uuid.NewString()))
	created, err := store.Enqueue(context.Background(), AbeeDailySummaryJob{Environment: "test", AppID: "cli_dev", ChatID: "oc_group",
		LocalDate: start, RunKind: "debug", DebugRunID: "smoke", WindowStart: start, WindowEnd: end})
	if err != nil || !created {
		t.Fatalf("delayed debug enqueue created=%v err=%v", created, err)
	}
	mock.ExpectExec(`(?s)INSERT INTO lark_abee_daily_summary_jobs.*available_at.*ON CONFLICT`).
		WithArgs("test", "cli_dev", "2026-10-19", start.UTC(), end.UTC(), due.UTC(), "oc_group", start.UTC()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	count, err := store.EnqueueEligibleDailyChats(context.Background(), "test", "cli_dev", start, start, end)
	if err != nil || count != 1 {
		t.Fatalf("delayed formal enqueue count=%d err=%v", count, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeDailyTodoStatusPostgresFormalClaimTime(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("UTC+08:00", 8*3600)
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, zone)
	end := start.AddDate(0, 0, 1)
	due := time.Date(2026, 10, 20, 8, 30, 0, 0, zone)
	appID := "req6493-" + uuid.NewString()
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`CREATE TEMP TABLE lark_chat_bindings
(chat_id text, object_type text, bind_source text, deleted_at timestamptz, created_at timestamptz) ON COMMIT DROP`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO lark_chat_bindings (chat_id, object_type, bind_source, created_at)
VALUES ('oc_group', 'requirement', 'auto', ?)`, start.AddDate(0, 0, -1)).Error; err != nil {
			return err
		}
		store := &abeeDailySummaryJobRepository{db: tx, testEnvironment: "test", testAppID: appID,
			testChatID: "oc_group", todoStatusSendTime: "08:30"}
		count, err := store.EnqueueEligibleDailyChats(context.Background(), "test", appID, start, start, end)
		if err != nil || count != 1 {
			t.Fatalf("formal delayed enqueue count=%d err=%v", count, err)
		}
		var row struct {
			AvailableAt time.Time `gorm:"column:available_at"`
		}
		if err := tx.Raw(`SELECT available_at FROM lark_abee_daily_summary_jobs
WHERE environment = 'test' AND app_id = ? AND chat_id = 'oc_group'`, appID).Scan(&row).Error; err != nil || !row.AvailableAt.Equal(due) {
			t.Fatalf("persisted claim time=%s want=%s err=%v", row.AvailableAt, due, err)
		}
		return fmt.Errorf("rollback disposable schedule test")
	})
	if err == nil || err.Error() != "rollback disposable schedule test" {
		t.Fatalf("disposable schedule transaction did not roll back: %v", err)
	}
}
