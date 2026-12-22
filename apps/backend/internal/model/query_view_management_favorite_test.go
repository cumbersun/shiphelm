package model

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestCreateManagedViewFavoritesTransaction(t *testing.T) {
	for _, tc := range []struct {
		name, folder string
		fail         bool
	}{
		{name: "favorites committed with new view", folder: "folder"},
		{name: "favorite failure rolls back new view", folder: "folder", fail: true},
		{name: "unfiled view has no automatic favorites"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			writer := NewQueryViewModel(sqlx.NewSqlConnFromDB(db)).(*defaultQueryViewModel)
			mock.ExpectBegin()
			if tc.folder != "" {
				mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM query_view_folders WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`)).WithArgs(tc.folder).
					WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(tc.folder))
			}
			mock.ExpectExec(`insert into "public"\."query_views"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO query_view_settings`).WithArgs("view", tc.folder, "{}").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO view_spaces`).WithArgs("view", "space").WillReturnResult(sqlmock.NewResult(0, 1))
			if tc.folder != "" {
				expectation := mock.ExpectExec(`(?s)INSERT INTO query_view_favorites.*SELECT user_id,'view',\$1.*kind='folder' AND target_id=\$2.*ON CONFLICT DO NOTHING`).WithArgs("view", tc.folder)
				if tc.fail {
					expectation.WillReturnError(errors.New("favorite write failed"))
				} else {
					expectation.WillReturnResult(sqlmock.NewResult(0, 2))
				}
			}
			if tc.fail {
				mock.ExpectRollback()
			} else {
				mock.ExpectCommit()
			}
			err = writer.CreateManagedWithMembersAndQuickFilters(context.Background(), &QueryView{Id: "view"}, nil, nil, tc.folder, "{}", []string{"space"})
			if (err != nil) != tc.fail {
				t.Fatalf("error = %v, want failure %v", err, tc.fail)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
