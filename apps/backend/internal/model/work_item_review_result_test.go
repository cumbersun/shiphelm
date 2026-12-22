package model

import (
	"context"
	"database/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"testing"
)

func TestRuntimeFieldsPersistReviewResult(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewWorkItemsModel(sqlx.NewSqlConnFromDB(db))
	for _, result := range []sql.NullString{{String: "passed", Valid: true}, {String: "failed", Valid: true}, {}} {
		mock.ExpectExec(`update .*work_items.*review_result = \$15 where id = \$1`).WithArgs("review-1", "", "", nil, "pending", nil, nil, nil, nil, nil, nil, "", sqlmock.AnyArg(), nil, result).WillReturnResult(sqlmock.NewResult(0, 1))
		if err := store.UpdateRuntimeFields(context.Background(), &WorkItems{Id: "review-1", Status: "pending", ReviewResult: result}); err != nil {
			t.Fatal(err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
