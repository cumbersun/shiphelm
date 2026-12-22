package model

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestIsSpaceOwnerRequiresMatchingSpaceResource(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	model := NewRoleAssignmentsModel(sqlx.NewSqlConnFromDB(db))
	mock.ExpectQuery(`(?s)SELECT EXISTS .*ra\.role_type = 'OWNER'.*ra\.resource_id = \$2`).
		WithArgs("user-1", "space-rina03").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	ok, err := model.IsSpaceOwner(context.Background(), "user-1", "space-rina03")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected scoped owner assignment to match")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
