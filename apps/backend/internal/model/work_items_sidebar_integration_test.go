package model

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// REQ5206_TEST_DSN must point to disposable PostgreSQL. The transaction-local
// table leaves public business tables untouched and is rolled back after testing.
func TestSidebarWorkItemsCompleteReadPostgres(t *testing.T) {
	dsn := os.Getenv("REQ5206_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ5206_TEST_DSN is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	columns := []string{}
	rowType := reflect.TypeOf(WorkItems{})
	for i := 0; i < rowType.NumField(); i++ {
		field := rowType.Field(i)
		columnType := "text"
		switch field.Type {
		case reflect.TypeOf(time.Time{}):
			columnType = "timestamptz not null default now()"
		case reflect.TypeOf(sql.NullTime{}):
			columnType = "timestamptz"
		case reflect.TypeOf(""):
			columnType = "text not null default ''"
		}
		columns = append(columns, fmt.Sprintf("%s %s", field.Tag.Get("db"), columnType))
	}
	if _, err = tx.Exec("create temporary table sidebar_work_items (" + strings.Join(columns, ",") + ") on commit drop"); err != nil {
		t.Fatal(err)
	}
	m := &customWorkItemsModel{defaultWorkItemsModel: &defaultWorkItemsModel{conn: sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx)), table: "sidebar_work_items"}}
	for i := 0; i < 101; i++ {
		result := "passed"
		if i == 100 {
			result = "failed"
		}
		_, err = tx.Exec("insert into sidebar_work_items (id,requirement_id,review_result,created_at) values ($1,'req',$2,$3)", fmt.Sprint(i), result, time.Unix(int64(i), 0))
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = tx.Exec("insert into sidebar_work_items (id,requirement_id,review_result,deleted_at) values ('deleted','req','failed',now()),('other','other','failed',null)"); err != nil {
		t.Fatal(err)
	}
	read := func(want int) []*WorkItems {
		t.Helper()
		rows, err := m.FindByRequirementIDs(context.Background(), []string{"req"})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != want {
			t.Fatalf("got %d rows, want %d", len(rows), want)
		}
		return rows
	}
	rows := read(101)
	if rows[100].ReviewResult.String != "failed" {
		t.Fatal("last-page failure missing")
	}
	if _, err = tx.Exec("update sidebar_work_items set review_result=null where id='100'"); err != nil {
		t.Fatal(err)
	}
	if read(101)[100].ReviewResult.Valid {
		t.Fatal("cleared result retained")
	}
	if err = m.SoftDelete(context.Background(), "100"); err != nil {
		t.Fatal(err)
	}
	read(100)
}
