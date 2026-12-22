package repo

import (
	"context"
	"errors"
	platformtypes "gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

func TestBoardQuickFilterSQLContract(t *testing.T) {
	for _, tc := range []struct {
		filter    platformtypes.WorkbenchQuickFilter
		predicate string
	}{
		{platformtypes.WorkbenchQuickFilterUnscheduled, "wi.planned_start_at IS NULL AND wi.planned_end_at IS NULL"},
		{platformtypes.WorkbenchQuickFilterOverdue, "COALESCE(wi.planned_end_at, wi.planned_start_at) AT TIME ZONE 'Asia/Shanghai'"},
		{platformtypes.WorkbenchQuickFilterDueToday, "wi.planned_end_at AT TIME ZONE 'Asia/Shanghai'"},
		{platformtypes.WorkbenchQuickFilterStartsToday, "wi.planned_start_at AT TIME ZONE 'Asia/Shanghai'"},
	} {
		t.Run(string(tc.filter), func(t *testing.T) {
			matcher := sqlmock.QueryMatcherFunc(func(_ string, actual string) error {
				if !strings.Contains(actual, "COALESCE(wi.completed_at, b.closed_at) >=") {
					return errors.New("missing completion-time window in board query")
				}
				if !strings.Contains(actual, tc.predicate) || !strings.Contains(actual, "wi.work_item_type <>") {
					return errors.New("missing task filter before pagination: " + actual)
				}
				predicateIndex := strings.LastIndex(actual, tc.predicate)
				if limit := strings.LastIndex(actual, "LIMIT"); limit >= 0 && predicateIndex > limit {
					return errors.New("filter after limit")
				}
				if tc.filter == platformtypes.WorkbenchQuickFilterOverdue && (!strings.Contains(actual, "wi.status <> 'completed'") || !strings.Contains(actual, "overdueHint") || !strings.Contains(actual, "<")) {
					return errors.New("missing overdue completion/hint/date rule")
				}
				return nil
			})
			sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			r := &workbenchBoardRepository{db: db}
			day := time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC)
			filter := platformtypes.WorkbenchBoardFilter{QuickFilter: tc.filter, FilterReferenceDay: day}
			row := func() *sqlmock.Rows {
				return sqlmock.NewRows([]string{"id", "total_count", "requirement_count"}).AddRow("a", 3, 2)
			}
			mock.ExpectQuery("filtered column").WillReturnRows(row())
			rows, total, err := r.FindBoardColumnItems(context.Background(), "u", day.Add(-7*24*time.Hour), "pending", nil, 2, filter)
			if err != nil || total != 3 || len(rows) != 1 || rows[0].RequirementCount != 2 {
				t.Fatalf("filtered count mapping %v %d %+v", err, total, rows)
			}
			mock.ExpectQuery("filtered hydration").WillReturnRows(row())
			if _, err = r.FindBoardRequirementItems(context.Background(), "u", day, "pending", []string{"req"}, filter); err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("unpaginated").WillReturnRows(row())
			if _, err = r.FindBoardItems(context.Background(), "u", day, filter); err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("past end").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery("fallback count").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
			_, total, err = r.FindBoardColumnItems(context.Background(), "u", day, "pending", &WorkbenchBoardCursor{ID: "z", UnscheduledRank: 1}, 2, filter)
			if err != nil || total != 3 {
				t.Fatalf("fallback=%d %v", total, err)
			}
			mock.ExpectQuery("failure").WillReturnError(errors.New("db failure"))
			if _, _, err = r.FindBoardColumnItems(context.Background(), "u", day, "pending", nil, 2, filter); err == nil {
				t.Fatal("database error hidden")
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCompletionWindowDoesNotShiftColumnSortReferenceDay(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// 上海 9 月 11 日 01:00：完成起点为上海 9 月 5 日零点，排序仍沿用 UTC 9 月 10 日。
	since := time.Date(2026, 9, 4, 16, 0, 0, 0, time.UTC)
	day := time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT board_items").
		WithArgs("2026-09-10", "2026-09-10", "bug", "skipped", "u", "TERMINATED", since, "completed", 2).
		WillReturnRows(sqlmock.NewRows([]string{"id", "total_count"}).AddRow("a", 1))
	r := &workbenchBoardRepository{db: db}
	_, total, err := r.FindBoardColumnItems(context.Background(), "u", since, "completed", nil, 2,
		platformtypes.WorkbenchBoardFilter{QuickFilter: platformtypes.WorkbenchQuickFilterAll, SortReferenceDay: day})
	if err != nil || total != 1 {
		t.Fatalf("query result total=%d err=%v", total, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
