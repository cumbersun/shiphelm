package model

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestPermissionItemsHasPermissionUsesExactPathAndMethod(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	permissionModel := NewPermissionItemsModel(sqlx.NewSqlConnFromDB(db))
	query := `SELECT EXISTS ( SELECT 1 FROM permission_items WHERE id = ANY($1::uuid[]) AND api_path = $2 AND http_method = $3 AND deleted_at IS NULL )`
	mock.ExpectQuery(regexp.QuoteMeta(query)).
		WithArgs(sqlmock.AnyArg(), "/api/requirements/req-1", "PATCH").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	allowed, err := permissionModel.HasPermission(
		context.Background(),
		[]string{"81000000-0000-0000-0000-000000000005"},
		"/api/requirements/req-1",
		"PATCH",
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}

	mock.ExpectQuery(regexp.QuoteMeta(query)).
		WithArgs(sqlmock.AnyArg(), "/api/requirements/req-2", "PATCH").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	allowed, err = permissionModel.HasPermission(
		context.Background(),
		[]string{"81000000-0000-0000-0000-000000000005"},
		"/api/requirements/req-2",
		"PATCH",
	)
	if err != nil || allowed {
		t.Fatalf("mismatched exact path allowed=%v err=%v", allowed, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
