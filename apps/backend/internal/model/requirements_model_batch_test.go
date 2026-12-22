package model

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestRequirementsGetSpaceIDsByRequirementIDsBatchesDistinctIDs(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(
		func(expected, actual string) error {
			normalize := func(s string) string {
				return strings.ToLower(strings.Join(strings.Fields(s), " "))
			}
			if normalize(expected) != normalize(actual) {
				return fmt.Errorf("query mismatch:\n want %s\n  got %s", normalize(expected), normalize(actual))
			}
			return nil
		},
	)))

	model := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	query := `select r.id, p.space_id from "public"."requirements" r join projects p on r.project_id = p.id where r.id in ($1,$2) and r.deleted_at is null and p.deleted_at is null`
	mock.ExpectQuery(query).
		WithArgs("req-1", "req-2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "space_id"}).
			AddRow("req-1", "space-1").
			AddRow("req-2", "space-2"))

	got, err := model.GetSpaceIDsByRequirementIDs(context.Background(), []string{"req-1", "req-2", "req-1", " "})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["req-1"] != "space-1" || got["req-2"] != "space-2" {
		t.Fatalf("got = %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementsGetSpaceIDsByRequirementIDsSkipsEmptyInput(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	model := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	got, err := model.GetSpaceIDsByRequirementIDs(context.Background(), []string{" ", "", "  "})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got = %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
