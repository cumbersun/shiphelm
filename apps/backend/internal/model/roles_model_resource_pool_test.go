package model

import (
	"context"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestFindActiveRoleIDsResolvedByDisplayNameMapsPrdAliasesInOrder(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	query := `(?s)select id from "public"\."roles" where deleted_at is null and status = 'ACTIVE'.*lower\(trim\(role_key\)\).*lower\(trim\(name\)\).*order by sort_order asc`
	mock.ExpectQuery(query).WithArgs("ENGINE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("engine-id"))
	mock.ExpectQuery(query).WithArgs("QC").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("qc-id"))

	model := NewRolesModel(sqlx.NewSqlConnFromDB(db))
	got, err := model.FindActiveRoleIDsResolvedByDisplayName(context.Background(), "Tao-Engine-QCO-RDJ")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"engine-id", "qc-id"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("resolved role IDs = %v, want ordered IDs %v", got, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFindActiveRoleIDsResolvedByDisplayNameMapsUnknownRoleToOther(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	query := `(?s)select id from "public"\."roles" where deleted_at is null and status = 'ACTIVE'.*lower\(trim\(role_key\)\).*lower\(trim\(name\)\).*order by sort_order asc`
	mock.ExpectQuery(query).WithArgs("OTHER").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("other-id"))

	model := NewRolesModel(sqlx.NewSqlConnFromDB(db))
	got, err := model.FindActiveRoleIDsResolvedByDisplayName(context.Background(), "Tao-Unknown-RDJ")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"other-id"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("resolved role IDs = %v, want %v", got, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
