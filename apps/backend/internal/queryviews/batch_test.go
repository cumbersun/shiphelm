package queryviews

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"reflect"
	"testing"
)

func TestBatchSettingsPreservesDefaultsRevisionAndInheritedGrants(t *testing.T) {
	conn, mock, _ := sqlmock.New()
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT.*FROM query_view_settings WHERE view_id IN").WillReturnRows(sqlmock.NewRows([]string{"view_id", "folder_id", "settings", "revision"}).
		AddRow("one", "child", `{"viewType":"fixed","itemIds":["item"],"columnWidths":{"name":120}}`, 7).
		AddRow("two", "child", `{}`, 3))
	mock.ExpectQuery("SELECT.*FROM query_view_folders").WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "scope", "owner_id", "read_user_ids", "write_user_ids"}).
		AddRow("child", "space", "personal", "owner", `["reader"]`, `["writer"]`))
	settings, folders, err := (Store{DB: db}).BatchSettings(context.Background(), []string{"one", "two", "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if settings["one"].Revision != 7 || settings["one"].ViewType != "fixed" || !reflect.DeepEqual(settings["one"].ItemIDs, []string{"item"}) {
		t.Fatalf("lost settings: %+v", settings)
	}
	if settings["legacy"].ViewType != "condition" || settings["legacy"].ColumnWidths == nil || settings["two"].FixedLeft == nil {
		t.Fatalf("lost defaults: %+v", settings)
	}
	for _, tc := range []struct {
		actor                Actor
		read, edit, maintain bool
	}{
		{Actor{ID: "owner"}, true, true, true}, {Actor{ID: "reader"}, true, false, false},
		{Actor{ID: "writer"}, true, true, false}, {Actor{ID: "stranger"}, false, false, false},
		{Actor{ID: "admin", Admin: true}, false, false, false},
	} {
		f := folders["child"]
		p := FolderViewPermissions(tc.actor, f)
		if CanReadFolder(tc.actor, f) != tc.read || p.CanEdit != tc.edit || p.CanDelete != tc.maintain || p.CanEditInfo != tc.maintain || p.CanCopy != tc.maintain || p.CanChangeVisibility {
			t.Fatalf("%s: %+v", tc.actor.ID, p)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestBatchSettingsEmptyAndFailures(t *testing.T) {
	conn, mock, _ := sqlmock.New()
	defer conn.Close()
	db, _ := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if _, _, err := (Store{DB: db}).BatchSettings(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	want := errors.New("unavailable")
	mock.ExpectQuery("SELECT.*FROM query_view_settings").WillReturnError(want)
	if _, _, err := (Store{DB: db}).BatchSettings(context.Background(), []string{"one"}); !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBatchSettingsRejectsMalformedConfiguration(t *testing.T) {
	conn, mock, _ := sqlmock.New()
	defer conn.Close()
	db, _ := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	mock.ExpectQuery("SELECT.*FROM query_view_settings").WillReturnRows(sqlmock.NewRows([]string{"view_id", "folder_id", "settings", "revision"}).AddRow("bad", "", "{", 1))
	if _, _, err := (Store{DB: db}).BatchSettings(context.Background(), []string{"bad"}); err == nil {
		t.Fatal("malformed JSON silently accepted")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
