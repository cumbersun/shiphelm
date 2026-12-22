package model

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestFindOneByUserKeyFoldIgnoresCase(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	columns := strings.Split(strings.ReplaceAll(usersRows, `"`, ""), ",")
	values := make([]driver.Value, len(columns))
	for i, column := range columns {
		switch column {
		case "id":
			values[i] = "user-hankin"
		case "user_key":
			values[i] = "Hankin-BE"
		case "username":
			values[i] = "Hankin"
		case "status":
			values[i] = "ACTIVE"
		case "extra":
			values[i] = "{}"
		case "created_at", "updated_at":
			values[i] = time.Now()
		}
	}
	mock.ExpectQuery(`select .* from "public"\."users" where LOWER\(user_key\) = LOWER\(\$1\) order by case when user_key = \$1 then 0 else 1 end limit 1`).
		WithArgs("Hankin-be").
		WillReturnRows(sqlmock.NewRows(columns).AddRow(values...))

	got, err := NewUsersModel(sqlx.NewSqlConnFromDB(db)).FindOneByUserKeyFold(context.Background(), "Hankin-be")
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Id != "user-hankin" || got.UserKey != "Hankin-BE" {
		t.Fatalf("user = %#v", got)
	}
}
