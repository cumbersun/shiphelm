package model

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"reflect"
	"testing"
)

func TestViewSpacesBatchPreservesMembershipAndEmptyResults(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()
	m := NewViewSpacesModel(sqlx.NewSqlConnFromDB(db)).(*defaultViewSpacesModel)
	mock.ExpectQuery("SELECT view_id::text,space_id::text").WithArgs("one", "two", "legacy").WillReturnRows(sqlmock.NewRows([]string{"view_id", "space_id"}).AddRow("one", "s1").AddRow("two", "s3").AddRow("one", "s2"))
	got, err := m.FindByViewIDs(context.Background(), []string{"one", "two", "legacy"})
	if err != nil || !reflect.DeepEqual(got["one"], []string{"s1", "s2"}) || !reflect.DeepEqual(got["two"], []string{"s3"}) || len(got["legacy"]) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if empty, err := m.FindByViewIDs(context.Background(), nil); err != nil || len(empty) != 0 {
		t.Fatalf("empty %+v %v", empty, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
