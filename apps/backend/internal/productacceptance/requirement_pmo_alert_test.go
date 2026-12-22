package productacceptance

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAlertRoutesToCurrentRequirementPMOs(t *testing.T) {
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT DISTINCT u.id::text FROM users`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("admin"))
	mock.ExpectQuery(`SELECT DISTINCT rp.user_id FROM requirement_participants rp`).WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow("pmo-a").AddRow("pmo-b"))
	for _, tc := range []struct{ req, pmo string }{{"req-a", "pmo-a"}, {"req-b", "pmo-b"}} {
		mock.ExpectQuery(`SELECT DISTINCT rp.user_id FROM requirement_participants rp`).WithArgs(tc.req).WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(tc.pmo))
		mock.ExpectQuery(`SELECT EXISTS`).WithArgs(tc.pmo, tc.req, tc.req).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	}
	grouped, allowed, unrouted, err := NewStore(db).routeAlertIssues(context.Background(), AlertScope{Environment: "test", PolicyKey: "weekly", PMOUserID: "obsolete-pmo"}, []AlertIssue{
		{Kind: "selection", ID: "a", RequirementID: "req-a", Published: true},
		{Kind: "selection", ID: "b", RequirementID: "req-b", Published: true},
	})
	if err != nil || unrouted != 0 || len(grouped["pmo-a"]) != 1 || grouped["pmo-a"][0].RequirementID != "req-a" || len(grouped["pmo-b"]) != 1 || grouped["pmo-b"][0].RequirementID != "req-b" || allowed["obsolete-pmo"] || len(grouped["admin"]) != 0 {
		t.Fatalf("grouped=%+v allowed=%+v unrouted=%d err=%v", grouped, allowed, unrouted, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRemovedRequirementPMOCannotReceiveResolvedAlert(t *testing.T) {
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT EXISTS`).WithArgs("former-pmo", "req", "req").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(`SELECT EXISTS`).WithArgs("former-pmo").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	visible, err := NewStore(db).resolvedAlertVisible(context.Background(), "former-pmo", AlertIssue{Kind: "delivery", RequirementID: "req", Published: true})
	if err != nil || visible {
		t.Fatalf("removed PMO visible=%t err=%v", visible, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementPMOCannotManageAnotherRequirement(t *testing.T) {
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT EXISTS`).WithArgs("pmo-a", "req-b", "req-b").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	err = NewStore(db).denyUnpublishedSelf(context.Background(), ManagementActor{UserID: "pmo-a", CanManage: true, RequirementScoped: true}, "req-b", "pd", true)
	if err != ErrForbidden {
		t.Fatalf("cross-requirement permission=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
