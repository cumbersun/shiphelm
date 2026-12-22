package model

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestUserSharesAnySpaceUsesGroupMembership(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	members := NewUserGroupMembersModel(sqlx.NewSqlConnFromDB(db))
	mock.ExpectQuery(`(?is)user_group_members ugm.*user_groups ug.*ugm\.deleted_at IS NULL.*ug\.space_id IN \(\$2,\$3\)`).
		WithArgs("user-2", "space-1", "space-2").
		WillReturnRows(sqlmock.NewRows([]string{"?column?"}).AddRow(1))
	shares, err := members.UserSharesAnySpace(context.Background(), " user-2 ", []string{"space-1", " ", "space-2"})
	if err != nil || !shares {
		t.Fatalf("shares=%v err=%v", shares, err)
	}

	mock.ExpectQuery(`(?is)user_group_members ugm.*user_groups ug`).
		WithArgs("user-missing", "space-1").
		WillReturnRows(sqlmock.NewRows([]string{"?column?"}))
	shares, err = members.UserSharesAnySpace(context.Background(), "user-missing", []string{"space-1"})
	if err != nil || shares {
		t.Fatalf("missing shares=%v err=%v", shares, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	shares, err = members.UserSharesAnySpace(context.Background(), "user-2", nil)
	if err != nil || shares {
		t.Fatalf("empty spaces shares=%v err=%v", shares, err)
	}
}
