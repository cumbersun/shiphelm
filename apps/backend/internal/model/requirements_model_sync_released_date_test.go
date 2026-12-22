package model

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestSyncReleasedDateWritesPerTerminalDates(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(
		func(_ string, actual string) error {
			normalized := strings.ToLower(strings.Join(strings.Fields(actual), " "))
			for _, fragment := range []string{
				"set released_date =",
				"fe_expected_release_date =",
				"app_expected_release_date =",
				"server_expected_release_date =",
				// released_date / 三端：兼容 …T23:59:59Z，按 UTC 截日，避免上海 +1
				"max((wi.planned_end_at at time zone 'utc')::date) as released_date",
				"max((wi.planned_end_at at time zone 'utc')::date) filter (where wi.release_tag = 'fe') as fe_expected_release_date",
				"max((wi.planned_end_at at time zone 'utc')::date) filter (where wi.release_tag = 'app') as app_expected_release_date",
				"max((wi.planned_end_at at time zone 'utc')::date) filter (where wi.release_tag = 'server') as server_expected_release_date",
				"rn.title in ($2)",
			} {
				if !strings.Contains(normalized, fragment) {
					return fmt.Errorf("sync released date sql missing %q: %s", fragment, actual)
				}
			}
			return nil
		},
	)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	requirementsModel := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	mock.ExpectExec("sync per-terminal released dates").
		WithArgs("req-1", "需求发布").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := requirementsModel.SyncReleasedDate(context.Background(), "req-1", []string{"需求发布"}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSyncReleasedDateSkipsEmptyRequirementID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	requirementsModel := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	if err := requirementsModel.SyncReleasedDate(context.Background(), "  ", []string{"需求发布"}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
