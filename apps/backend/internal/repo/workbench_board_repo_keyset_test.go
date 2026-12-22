package repo

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFindBoardColumnItemsUsesStableCompletionTimeAndKeysetCursor(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	completionExpression := regexp.QuoteMeta("COALESCE(wi.completed_at, b.closed_at)")
	epochExpression := regexp.QuoteMeta("TIMESTAMPTZ '1970-01-01 00:00:00+00'")
	mock.ExpectQuery(`(?s)SELECT board_items\.\*.*COUNT\(\*\) OVER\(\).*` + epochExpression + `.*sort_created_at.*` + completionExpression + `.*wi\.work_item_type <> \$[0-9]+.*sort_action_rank.*sort_urgency_rank.*sort_priority_rank.*sort_target_date.*sort_created_at.*sort_overdue_rank.*sort_unscheduled_rank.*sort_distance_days.*sort_date.*ORDER BY.*LIMIT`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "status", "updated_at", "total_count"}).
			AddRow("work-31", "任务三十一", "pending", time.Date(2026, 8, 24, 9, 0, 0, 0, time.UTC), 40))

	sortAt := time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)
	repository := &workbenchBoardRepository{db: gdb}
	rows, total, err := repository.FindBoardColumnItems(
		context.Background(),
		"user-1",
		sortAt.Add(-7*24*time.Hour),
		"pending",
		&WorkbenchBoardCursor{RequirementTitle: "需求一", RequirementID: "req-1", SortAt: &sortAt, ID: "work-30"},
		31,
	)
	if err != nil {
		t.Fatalf("FindBoardColumnItems error: %v", err)
	}
	if len(rows) != 1 || total != 40 {
		t.Fatalf("rows=%d total=%d, want 1 and 40", len(rows), total)
	}

	legacyOffset := 30
	mock.ExpectQuery(`(?s)SELECT board_items\.\*.*COUNT\(\*\) OVER\(\).*` + completionExpression + `.*wi\.work_item_type <> \$[0-9]+.*ORDER BY.*LIMIT.*OFFSET`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "status", "updated_at", "total_count"}).
			AddRow("work-31", "任务三十一", "pending", time.Date(2026, 8, 24, 9, 0, 0, 0, time.UTC), 40))
	legacyRows, legacyTotal, err := repository.FindBoardColumnItems(
		context.Background(),
		"user-1",
		sortAt.Add(-7*24*time.Hour),
		"pending",
		&WorkbenchBoardCursor{LegacyOffset: &legacyOffset},
		31,
	)
	if err != nil {
		t.Fatalf("legacy FindBoardColumnItems error: %v", err)
	}
	if len(legacyRows) != 1 || legacyTotal != 40 {
		t.Fatalf("legacy rows=%d total=%d, want 1 and 40", len(legacyRows), legacyTotal)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestFindBoardColumnItemsExcludesConfiguredSpacesBeforeCountingAndPaging(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	mock.ExpectQuery(`(?s)COUNT\(\*\) OVER\(\).*LEFT JOIN projects rp ON rp\.id = r\.project_id.*LEFT JOIN projects brp ON brp\.id = br\.project_id.*COALESCE\(rp\.space_id::text, brp\.space_id::text, ''\) NOT IN \(\$[0-9]+,\$[0-9]+\).*LIMIT`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "status", "updated_at", "total_count"}).
			AddRow("work-1", "保留任务", "pending", time.Date(2026, 9, 2, 9, 0, 0, 0, time.UTC), 1))

	repository := NewWorkbenchBoardRepository(
		gdb,
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
	)
	rows, total, err := repository.FindBoardColumnItems(
		context.Background(),
		"user-1",
		time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC),
		"pending",
		nil,
		30,
	)
	if err != nil {
		t.Fatalf("FindBoardColumnItems error: %v", err)
	}
	if len(rows) != 1 || total != 1 {
		t.Fatalf("rows=%d total=%d, want 1 and 1", len(rows), total)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestFindMentionsExcludesConfiguredSpaces(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	mock.ExpectQuery(`(?s)FROM requirement_comments AS c.*LEFT JOIN projects p ON p\.id = r\.project_id.*COALESCE\(p\.space_id::text, ''\) NOT IN \(\$[0-9]+,\$[0-9]+\).*ORDER BY c\.created_at DESC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_title", "requirement_no", "content", "created_at", "author_id", "author_name", "read"}))

	repository := NewWorkbenchBoardRepository(
		gdb,
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
	)
	rows, err := repository.FindMentions(
		context.Background(),
		"33333333-3333-4333-8333-333333333333",
		time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("FindMentions error: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows=%d, want 0", len(rows))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestMarkMentionReadRequiresMatchingComment(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	repository := &workbenchBoardRepository{db: gdb}
	now := time.Date(2026, 8, 31, 9, 0, 0, 0, time.UTC)

	mock.ExpectExec(`(?s)INSERT INTO workbench_message_reads.*FROM requirement_comments`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	err = repository.MarkMentionRead(context.Background(), "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", now)
	if !errors.Is(err, ErrWorkbenchMentionNotFound) {
		t.Fatalf("error=%v, want ErrWorkbenchMentionNotFound", err)
	}

	mock.ExpectExec(`(?s)INSERT INTO workbench_message_reads.*FROM requirement_comments`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := repository.MarkMentionRead(context.Background(), "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", now); err != nil {
		t.Fatalf("MarkMentionRead error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}
