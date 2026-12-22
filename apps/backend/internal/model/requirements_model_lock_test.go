package model

import (
	"context"
	"database/sql/driver"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestFindOneForUpdateLocksActiveRequirement(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	model := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	query := fmt.Sprintf("select %s from %s where id = $1 and deleted_at is null for update", requirementsRows, `"public"."requirements"`)
	now := time.Date(2026, 7, 14, 10, 0, 0, 123456000, time.UTC)
	values := make([]driver.Value, len(requirementsFieldNames))
	for i, field := range requirementsFieldNames {
		switch field {
		case "id":
			values[i] = "req-1"
		case "requirement_no":
			values[i] = "REQ-1"
		case "title":
			values[i] = "Title"
		case "description":
			values[i] = "Description"
		case "priority":
			values[i] = "P1"
		case "status":
			values[i] = "ACTIVE"
		case "current_phase_code":
			values[i] = "START"
		case "created_at", "updated_at":
			values[i] = now
		case "extra":
			values[i] = "{}"
		case "is_urgent", "requires_translation":
			values[i] = false
		case "requirement_type", "source_type":
			values[i] = "PRODUCT"
		default:
			values[i] = nil
		}
	}
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows(requirementsFieldNames).AddRow(values...))

	row, err := model.FindOneForUpdate(context.Background(), "req-1")
	if err != nil {
		t.Fatal(err)
	}
	if row.Id != "req-1" || !row.UpdatedAt.Equal(now) {
		t.Fatalf("row=%+v", row)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
