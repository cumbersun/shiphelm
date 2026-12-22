package repo

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// ResourcePoolSyncRunStatusHandler 直接把该结构体写进响应体，字段名就是 Web 端契约。
func TestResourcePoolSyncRunSerializesCamelCaseContract(t *testing.T) {
	completedAt := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	payload, err := json.Marshal(ResourcePoolSyncRun{
		Trigger:      string(ResourcePoolSyncTriggerManual),
		Status:       string(ResourcePoolSyncStatusSucceeded),
		CompletedAt:  &completedAt,
		AddedCount:   3,
		RemovedCount: 1,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{
		"id", "trigger", "status", "startedAt", "completedAt",
		"addedCount", "removedCount", "errorCode", "errorMessage",
	} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("sync run payload is missing %q: %s", key, payload)
		}
	}
	if decoded["status"] != string(ResourcePoolSyncStatusSucceeded) {
		t.Fatalf("status = %v", decoded["status"])
	}
	if decoded["addedCount"] != float64(3) || decoded["removedCount"] != float64(1) {
		t.Fatalf("counts = %v/%v", decoded["addedCount"], decoded["removedCount"])
	}
}

func TestFindLatestSuccessfulReturnsMostRecentSuccessfulRun(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	completedAt := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT .*FROM "resource_pool_sync_runs".*completed_at IS NOT NULL AND status = \$1.*ORDER BY completed_at DESC, created_at DESC`).
		WithArgs(string(ResourcePoolSyncStatusSucceeded), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "trigger", "status", "started_at", "completed_at", "added_count", "removed_count", "error_code", "error_message", "snapshot_hash", "created_at"}).
			AddRow(uuid.New(), "manual", "succeeded", completedAt.Add(-time.Minute), completedAt, 2, 1, nil, nil, "hash", completedAt.Add(-time.Minute)))

	run, err := NewResourcePoolSyncRunRepository(db).FindLatestSuccessful(context.Background())
	if err != nil {
		t.Fatalf("FindLatestSuccessful error: %v", err)
	}
	if run == nil || run.Status != string(ResourcePoolSyncStatusSucceeded) || run.CompletedAt == nil || !run.CompletedAt.Equal(completedAt) {
		t.Fatalf("latest run = %+v", run)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFindLatestSuccessfulReturnsNilWhenNoRunHasSucceeded(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)SELECT .*FROM "resource_pool_sync_runs".*completed_at IS NOT NULL AND status = \$1.*ORDER BY completed_at DESC, created_at DESC`).
		WithArgs(string(ResourcePoolSyncStatusSucceeded), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "trigger", "status", "started_at", "completed_at", "added_count", "removed_count", "error_code", "error_message", "snapshot_hash", "created_at"}))

	run, err := NewResourcePoolSyncRunRepository(db).FindLatestSuccessful(context.Background())
	if err != nil {
		t.Fatalf("FindLatestSuccessful error: %v", err)
	}
	if run != nil {
		t.Fatalf("latest run = %+v, want nil", run)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
