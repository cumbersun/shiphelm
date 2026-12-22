package queryviews

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCopyViewWithoutCreationPrivileges(t *testing.T) {
	for _, tc := range []struct {
		name, folder, folderScope, owner, expectedFolder string
	}{
		{name: "unfiled"},
		{name: "public folder", folder: "folder", folderScope: "space", expectedFolder: "folder"},
		{name: "inaccessible folder", folder: "private", folderScope: "personal", owner: "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id,scope").WithArgs("source").
				WillReturnRows(sqlmock.NewRows([]string{"id", "scope", "space_id"}).AddRow("source", "space", "space"))
			for _, table := range []string{"query_views", "query_view_members", "view_spaces", "query_view_quick_filters"} {
				mock.ExpectExec("INSERT INTO " + table).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectQuery("SELECT.*FROM query_view_settings").WithArgs("source").
				WillReturnRows(sqlmock.NewRows([]string{"folder_id", "settings", "revision"}).AddRow(tc.folder, "{}", 1))
			if tc.folder != "" {
				mock.ExpectQuery("SELECT.*FROM query_view_folders").WithArgs(tc.folder).
					WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "scope", "owner_id", "read_user_ids", "write_user_ids"}).
						AddRow(tc.folder, "space", tc.folderScope, tc.owner, "[]", "[]"))
			}
			mock.ExpectExec("INSERT INTO query_view_settings").WithArgs(sqlmock.AnyArg(), tc.expectedFolder, sqlmock.AnyArg()).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			id, err := (Store{DB: db}).CopyView(context.Background(), "source", "副本", "", Actor{ID: "reader"})
			if err != nil || id == "" {
				t.Fatalf("copy failed: id=%s err=%v", id, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
