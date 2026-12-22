package model

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func infoFieldString(value string) *string        { return &value }
func infoFieldClients(values ...string) *[]string { out := append([]string{}, values...); return &out }

func TestRequirementInfoFieldsUpdatePartialSQLContract(t *testing.T) {
	for _, tc := range []struct {
		name, columns               string
		requirementType, complexity *string
		clients                     *[]string
		args                        []driver.Value
	}{
		{"type", "info_review_requirement_type = $2", infoFieldString("其它"), nil, nil, []driver.Value{"req", "其它"}},
		{"complexity", "info_review_complexity = $2", nil, infoFieldString("L2"), nil, []driver.Value{"req", "L2"}},
		{"client types", "info_review_client_types = $2::text[]", nil, nil, infoFieldClients("web", "BE"), []driver.Value{"req", pq.Array([]string{"web", "BE"})}},
		{"explicit empty type", "info_review_requirement_type = $2", infoFieldString(""), nil, nil, []driver.Value{"req", ""}},
		{"explicit empty clients", "info_review_client_types = $2::text[]", nil, nil, infoFieldClients(), []driver.Value{"req", pq.Array([]string{})}},
		{"all three", "info_review_requirement_type = $2, info_review_complexity = $3, info_review_client_types = $4::text[]", infoFieldString("其它"), infoFieldString("L3"), infoFieldClients("web"), []driver.Value{"req", "其它", "L3", pq.Array([]string{"web"})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			mock.ExpectExec(`update "public"."requirements" set ` + tc.columns + `, updated_at = now() where id = $1 and deleted_at is null`).WithArgs(tc.args...).WillReturnResult(sqlmock.NewResult(0, 1))
			if err := NewRequirementsModel(sqlx.NewSqlConnFromDB(db)).UpdateInfoReviewFields(context.Background(), "req", tc.requirementType, tc.complexity, tc.clients); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRequirementInfoFieldsUpdatePropagatesStorageAndDeletedRows(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
		count   int64
		want    error
	}{
		{"missing or deleted", nil, 0, ErrNotFound},
		{"storage unavailable", errors.New("storage failed"), 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			expected := mock.ExpectExec("update .*info_review_complexity").WithArgs("req", "L2")
			if tc.failure != nil {
				expected.WillReturnError(tc.failure)
				tc.want = tc.failure
			} else {
				expected.WillReturnResult(sqlmock.NewResult(0, tc.count))
			}
			err = NewRequirementsModel(sqlx.NewSqlConnFromDB(db)).UpdateInfoReviewFields(context.Background(), "req", nil, infoFieldString("L2"), nil)
			if !errors.Is(err, tc.want) {
				t.Fatalf("storage failure=%v want %v", err, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
