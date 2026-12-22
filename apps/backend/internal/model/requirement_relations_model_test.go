package model

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestRequirementRelationsFindRelatedIDs(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	relations := NewRequirementRelationsModel(sqlx.NewSqlConnFromDB(db))
	mock.ExpectQuery(`(?is)SELECT CASE WHEN requirement_id = \$1 THEN target_id ELSE requirement_id END.*`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"case"}).AddRow("req-2").AddRow("req-3"))
	got, err := relations.FindRelatedIDs(context.Background(), "req-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "req-2" || got[1] != "req-3" {
		t.Fatalf("got %v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementRelationsFindRelatedIDsEmptyInput(t *testing.T) {
	relations := NewRequirementRelationsModel(nil)
	got, err := relations.FindRelatedIDs(context.Background(), " ")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestRequirementRelationsFindConnectedComponentIDsCastsSeedsToUUID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	seedIDs := []string{
		"f263add5-b40b-47b5-bd07-c9c7027fe719",
		"d9b3d651-3f29-4467-a7c1-0c65768b956b",
	}
	mock.ExpectQuery(`(?is)unnest\(ARRAY\[\$1::uuid,\$2::uuid\]\) AS req_id, 0 AS depth`).
		WithArgs(seedIDs[0], seedIDs[1]).
		WillReturnRows(sqlmock.NewRows([]string{"req_id"}).AddRow(seedIDs[0]).AddRow(seedIDs[1]))

	relations := NewRequirementRelationsModel(sqlx.NewSqlConnFromDB(db))
	got, err := relations.FindConnectedComponentIDs(context.Background(), seedIDs, 2)
	if err != nil {
		t.Fatalf("FindConnectedComponentIDs() error = %v", err)
	}
	if len(got) != len(seedIDs) || got[0] != seedIDs[0] || got[1] != seedIDs[1] {
		t.Fatalf("FindConnectedComponentIDs() = %v, want %v", got, seedIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
