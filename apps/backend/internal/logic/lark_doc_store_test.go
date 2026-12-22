package logic

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestLarkDocLeaseNameForApp(t *testing.T) {
	t.Parallel()
	a := larkDocLeaseNameForApp("cli_a")
	b := larkDocLeaseNameForApp("cli_b")
	if !strings.HasPrefix(a, "lark-doc-unfurl-") {
		t.Fatalf("prefix %q", a)
	}
	if a == b {
		t.Fatal("same app hash")
	}
	if larkDocLeaseNameForApp("cli_a") != a {
		t.Fatal("not stable")
	}
	if len(a) > 64 {
		t.Fatalf("lease name too long %q", a)
	}
}

func TestLarkDocUnfurlMigration_IsAdditive(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "..", "sql", "migrations", "add_lark_doc_unfurl.sql"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	upper := strings.ToUpper(text)
	inboxRaw, err := os.ReadFile(filepath.Join("..", "..", "sql", "migrations", "add_lark_doc_event_inbox.sql"))
	if err != nil {
		t.Fatal(err)
	}
	text += "\n" + string(inboxRaw)
	for _, table := range []string{"lark_doc_wiki_nodes", "lark_doc_sync_cursors", "lark_doc_event_inbox"} {
		if !strings.Contains(text, "CREATE TABLE IF NOT EXISTS "+table) {
			t.Fatalf("missing create %s", table)
		}
	}
	if strings.Contains(upper, "DROP TABLE") {
		t.Fatal("migration must not drop tables")
	}
}

func TestLarkDocDBStore_StoredOK(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT obj_token, subscribed_at FROM lark_doc_wiki_nodes`).
		WithArgs("n_a", "n_a", larkDocNodeStatusOK).
		WillReturnRows(sqlmock.NewRows([]string{"obj_token", "subscribed_at"}).AddRow("dox_a", time.Now()))
	if !(larkDocDBStore{db: db}).storedOK(context.Background(), "n_a") {
		t.Fatal("expected stored ok")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLarkDocDBStore_MarkOK(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectExec(`INSERT INTO lark_doc_wiki_nodes`).
		WithArgs("sp1", "n_a", "dox_a", "docx", larkDocNodeStatusOK, "").
		WillReturnResult(sqlmock.NewResult(1, 1))
	if err := (larkDocDBStore{db: db}).markOK(context.Background(), "sp1", "n_a", "dox_a", "docx"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLarkDocDBStore_SaveLoadCursor(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	store := larkDocDBStore{db: db}
	mock.ExpectExec(`INSERT INTO lark_doc_sync_cursors`).
		WithArgs(larkDocCursorName, `{"space_ids":["sp1"],"space_idx":0,"queue":[""],"visited":["sp1\u0000"]}`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	if err := store.save(context.Background(), larkDocWalkCursor{
		SpaceIDs: []string{"sp1"},
		Queue:    []string{""},
		Visited:  []string{"sp1\x00"},
	}); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT payload FROM lark_doc_sync_cursors`).
		WithArgs(larkDocCursorName).
		WillReturnRows(sqlmock.NewRows([]string{"payload"}).AddRow(
			`{"space_ids":["sp1"],"space_idx":0,"queue":[""],"visited":["sp1\u0000"]}`,
		))
	cur, err := store.load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !sameSpaceIDs(cur.SpaceIDs, []string{"sp1"}) || len(cur.Queue) != 1 || cur.Queue[0] != "" {
		t.Fatalf("cursor %+v", cur)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
