package taskengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	"github.com/DATA-DOG/go-sqlmock"
)

func TestDailyScanSkipsInvalidItemsAndCompletesRun(t *testing.T) {
	for _, field := range []string{"workspaceId", "workItemId"} {
		t.Run(field, func(t *testing.T) {
			item := backendclient.DailyRefreshItem{WorkspaceID: "11111111-1111-4111-8111-111111111111", WorkItemID: "22222222-2222-4222-8222-222222222222"}
			if field == "workspaceId" {
				item.WorkspaceID = ""
			} else {
				item.WorkItemID = ""
			}
			service, mock := dailyScanTestService(t, []backendclient.DailyRefreshItem{item})
			mock.ExpectQuery(`INSERT INTO task_progress_daily_runs`).WithArgs("2026-09-10").WillReturnRows(sqlmock.NewRows([]string{"cursor"}).AddRow(""))
			mock.ExpectExec(`UPDATE task_progress_daily_runs SET state`).WithArgs("SUCCEEDED", "", "2026-09-10").WillReturnResult(sqlmock.NewResult(0, 1))
			ran, err := service.RunDailyScan(context.Background(), DailyScannerConfig{Timezone: "Asia/Shanghai", Hour: 8, PageSize: 100})
			if !ran || err != nil {
				t.Fatalf("ran=%t error=%v; invalid %s must be skipped without job SQL", ran, err, field)
			}
		})
	}
}

func TestDailyScanJobFailureIncludesWorkItem(t *testing.T) {
	item := backendclient.DailyRefreshItem{WorkspaceID: "11111111-1111-4111-8111-111111111111", WorkItemID: "22222222-2222-4222-8222-222222222222"}
	service, mock := dailyScanTestService(t, []backendclient.DailyRefreshItem{item})
	cause := errors.New("database unavailable")
	mock.ExpectQuery(`INSERT INTO task_progress_daily_runs`).WillReturnRows(sqlmock.NewRows([]string{"cursor"}).AddRow(""))
	mock.ExpectBegin().WillReturnError(cause)
	_, err := service.RunDailyScan(context.Background(), DailyScannerConfig{Timezone: "Asia/Shanghai", Hour: 8, PageSize: 100})
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), item.WorkItemID) {
		t.Fatalf("error = %v; want work item and original cause", err)
	}
}

func TestManualDailyScanBypassesScheduleAndPreservesLease(t *testing.T) {
	for _, acquired := range []bool{true, false} {
		t.Run(fmt.Sprint(acquired), func(t *testing.T) {
			service, mock := dailyScanTestService(t, nil)
			rows := sqlmock.NewRows([]string{"cursor"})
			if acquired {
				rows.AddRow("")
			}
			mock.ExpectQuery(`INSERT INTO task_progress_daily_runs`).WithArgs("2026-09-10").WillReturnRows(rows)
			if acquired {
				mock.ExpectExec(`UPDATE task_progress_daily_runs SET state`).WithArgs("SUCCEEDED", "", "2026-09-10").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			ran, err := service.RunDailyScanNow(context.Background(), DailyScannerConfig{Timezone: "Asia/Shanghai", Hour: 23, Minute: 59, PageSize: 100})
			if err != nil || ran != acquired {
				t.Fatalf("ran=%t error=%v", ran, err)
			}
		})
	}
}

func TestScheduledDailyScanStillWaitsForConfiguredTime(t *testing.T) {
	service, _ := dailyScanTestService(t, nil)
	ran, err := service.RunDailyScan(context.Background(), DailyScannerConfig{Timezone: "Asia/Shanghai", Hour: 23, Minute: 59})
	if err != nil || ran {
		t.Fatalf("ran=%t error=%v", ran, err)
	}
}

func TestCronTriggeredDailyScanDoesNotDependOnClockEquality(t *testing.T) {
	service, mock := dailyScanTestService(t, nil)
	mock.ExpectQuery(`INSERT INTO task_progress_daily_runs`).WithArgs("2026-09-10").
		WillReturnRows(sqlmock.NewRows([]string{"cursor"}).AddRow(""))
	mock.ExpectExec(`UPDATE task_progress_daily_runs SET state`).WithArgs("SUCCEEDED", "", "2026-09-10").
		WillReturnResult(sqlmock.NewResult(0, 1))
	ran, err := service.RunCronDailyScan(context.Background(), DailyScannerConfig{
		Timezone: "Asia/Shanghai",
		Hour:     23,
		Minute:   59,
		PageSize: 100,
	})
	if err != nil || !ran {
		t.Fatalf("ran=%t error=%v", ran, err)
	}
}

func TestManualDailyScanSkipsInvalidAndDuplicateJobs(t *testing.T) {
	item := backendclient.DailyRefreshItem{WorkspaceID: "11111111-1111-4111-8111-111111111111", WorkItemID: "22222222-2222-4222-8222-222222222222"}
	service, mock := dailyScanTestService(t, []backendclient.DailyRefreshItem{{WorkItemID: "invalid"}, item})
	mock.ExpectQuery(`INSERT INTO task_progress_daily_runs`).WithArgs("2026-09-10").WillReturnRows(sqlmock.NewRows([]string{"cursor"}).AddRow(""))
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO task_progress_subjects`).WithArgs(item.WorkspaceID, item.WorkItemID).
		WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(2))
	mock.ExpectExec(`INSERT INTO task_progress_jobs`).WithArgs(sqlmock.AnyArg(), item.WorkspaceID, item.WorkItemID, "", int64(2), "2026-09-10").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback() // duplicate does not advance generation or replace active_job_id
	mock.ExpectExec(`UPDATE task_progress_daily_runs SET state`).WithArgs("SUCCEEDED", "", "2026-09-10").WillReturnResult(sqlmock.NewResult(0, 1))
	ran, err := service.RunDailyScanNow(context.Background(), DailyScannerConfig{Timezone: "Asia/Shanghai", Hour: 23})
	if err != nil || !ran {
		t.Fatalf("ran=%t error=%v", ran, err)
	}
}

func TestManualDailyScanStoreFailurePropagates(t *testing.T) {
	service, mock := dailyScanTestService(t, nil)
	cause := errors.New("database unavailable")
	mock.ExpectQuery(`INSERT INTO task_progress_daily_runs`).WithArgs("2026-09-10").WillReturnError(cause)
	ran, err := service.RunDailyScanNow(context.Background(), DailyScannerConfig{Timezone: "Asia/Shanghai", Hour: 23})
	if ran || !errors.Is(err, cause) {
		t.Fatalf("ran=%t error=%v", ran, err)
	}
}

func TestDailyScanSkipsInvalidPagesAndStillCreatesValidJob(t *testing.T) {
	item := backendclient.DailyRefreshItem{WorkspaceID: "11111111-1111-4111-8111-111111111111", WorkItemID: "22222222-2222-4222-8222-222222222222"}
	service, mock := dailyScanPagesTestService(t, map[string]backendclient.DailyRefreshPage{
		"":          {Items: []backendclient.DailyRefreshItem{{WorkspaceID: "", WorkItemID: "invalid-1"}}, HasMore: true, NextCursor: "invalid-1"},
		"invalid-1": {Items: []backendclient.DailyRefreshItem{{WorkspaceID: item.WorkspaceID, WorkItemID: "  "}, item}},
	})
	mock.ExpectQuery(`INSERT INTO task_progress_daily_runs`).WithArgs("2026-09-10").WillReturnRows(sqlmock.NewRows([]string{"cursor"}).AddRow(""))
	mock.ExpectExec(`UPDATE task_progress_daily_runs SET state`).WithArgs("RUNNING", "invalid-1", "2026-09-10").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO task_progress_subjects`).WithArgs(item.WorkspaceID, item.WorkItemID).
		WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(1))
	mock.ExpectExec(`(?s)INSERT INTO task_progress_jobs.*'DAILY_CALCULATION'.*'DAILY_SCAN'.*'READY'`).WithArgs(sqlmock.AnyArg(), item.WorkspaceID, item.WorkItemID, "", int64(1), "2026-09-10").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE task_progress_subjects SET active_job_id`).WithArgs(sqlmock.AnyArg(), item.WorkspaceID, item.WorkItemID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec(`UPDATE task_progress_daily_runs SET state`).WithArgs("SUCCEEDED", "", "2026-09-10").WillReturnResult(sqlmock.NewResult(0, 1))
	ran, err := service.RunDailyScan(context.Background(), DailyScannerConfig{Timezone: "Asia/Shanghai", Hour: 8, PageSize: 100})
	if !ran || err != nil {
		t.Fatalf("ran=%t error=%v", ran, err)
	}
}

func dailyScanTestService(t *testing.T, items []backendclient.DailyRefreshItem) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	return dailyScanPagesTestService(t, map[string]backendclient.DailyRefreshPage{"": {Items: items, LocalDate: "2026-09-10"}})
}

func dailyScanPagesTestService(t *testing.T, pages map[string]backendclient.DailyRefreshPage) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		db.Close()
	})
	store, err := taskenginestore.NewStore(db, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/task-progress/work-items/daily-refresh" || r.URL.Query().Get("localDate") != "2026-09-10" || r.URL.Query().Get("pageSize") != "100" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		page, ok := pages[r.URL.Query().Get("cursor")]
		if !ok {
			t.Errorf("unexpected cursor: %s", r.URL)
			http.Error(w, "unexpected cursor", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	t.Cleanup(server.Close)
	client, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return &Service{store: store, backend: client, now: func() time.Time { return time.Date(2026, 9, 10, 1, 31, 0, 0, time.UTC) }}, mock
}
