package model

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestRequirementsInsertPriorityDefaultsAtPersistenceBoundary(t *testing.T) {
	for _, tc := range []struct{ input, want string }{{"", "P2"}, {"  ", "P2"}, {"P0", "P0"}, {"P1", "P1"}, {"P2", "P2"}, {"P3", "P3"}} {
		t.Run(tc.input, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			args := make([]driver.Value, 42)
			for i := range args {
				args[i] = sqlmock.AnyArg()
			}
			args[7] = tc.want
			stop := errors.New("insert boundary reached")
			mock.ExpectQuery(`insert into "public"\."requirements"`).WithArgs(args...).WillReturnError(stop)
			_, err = NewRequirementsModel(sqlx.NewSqlConnFromDB(db)).Insert(context.Background(), &Requirements{Priority: tc.input})
			if !errors.Is(err, stop) {
				t.Fatalf("priority %q did not reach SQL as %q: %v", tc.input, tc.want, err)
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
