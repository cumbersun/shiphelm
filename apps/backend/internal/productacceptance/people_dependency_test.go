package productacceptance

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRosterSQLFailureIsNotMissingPeople(t *testing.T) {
	const pmo = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const business = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	for _, failAt := range []string{"PMO account", "Leader account"} {
		t.Run(failAt, func(t *testing.T) {
			connection, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			unavailable := errors.New("test database unavailable")
			lookupPMO := mock.ExpectQuery(`SELECT count\(\*\) FROM "users"`).WithArgs(pmo)
			if failAt == "PMO account" {
				lookupPMO.WillReturnError(unavailable)
			} else {
				lookupPMO.WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
				mock.ExpectQuery(`SELECT "id" FROM "users"`).WithArgs("leader").WillReturnError(unavailable)
			}
			roster, err := NewStore(db).ResolveRoster(context.Background(), map[string][]string{"leader": {business}}, pmo, []string{business})
			if !errors.Is(err, unavailable) {
				t.Fatalf("SQL failure became a successful/semantic resolution: %+v err=%v", roster, err)
			}
			if len(roster.Leaders) != 0 || len(roster.Errors) != 0 || len(roster.OwnerErrors) != 0 {
				t.Fatalf("SQL failure was replaced by missing-person diagnostics: %+v", roster)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
