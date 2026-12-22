package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// Only transaction-local tables are created; rollback removes all test data.
func TestRequirementDeletePersistenceIntegration(t *testing.T) {
	dsn := os.Getenv("REQ5343_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ5343_TEST_DSN not configured")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var columns []string
	rowType := reflect.TypeOf(Requirements{})
	for i := 0; i < rowType.NumField(); i++ {
		field := rowType.Field(i)
		sqlType := "text"
		switch field.Type.String() {
		case "time.Time", "sql.NullTime":
			sqlType = "timestamptz"
		case "bool":
			sqlType = "boolean"
		case "sql.NullInt64":
			sqlType = "bigint"
		case "pq.StringArray":
			sqlType = "text[]"
		}
		if field.Tag.Get("db") == "created_at" || field.Tag.Get("db") == "updated_at" {
			sqlType += " NOT NULL DEFAULT now()"
		}
		columns = append(columns, fmt.Sprintf("%s %s", field.Tag.Get("db"), sqlType))
	}
	if _, err := tx.Exec("CREATE TEMP TABLE requirements (" + strings.Join(columns, ",") + ") ON COMMIT DROP"); err != nil {
		t.Fatal(err)
	}
	m := NewRequirementsModel(sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))).(*customRequirementsModel)
	m.table = `"pg_temp"."requirements"`
	ctx := context.Background()
	row := &Requirements{Id: "req-5343", RequirementNo: "REQ-5343", Title: "Original", Status: "ACTIVE", Extra: "{}", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if _, err := m.Insert(ctx, row); err != nil {
		t.Fatal(err)
	}
	stale, err := m.FindOne(ctx, row.Id)
	if err != nil {
		t.Fatal(err)
	}
	row.Title = "Before deletion"
	if err := m.Update(ctx, row); err != nil {
		t.Fatal(err)
	}
	row.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
	row.UpdatedBy = sql.NullString{String: "admin-1", Valid: true}
	if err := m.Update(ctx, row); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FindOne(ctx, row.Id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted ID readable: %v", err)
	}
	if _, err := m.FindOneByRequirementNo(ctx, row.RequirementNo); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted number readable: %v", err)
	}
	stale.Title = "Late save from another tab"
	if err := m.Update(ctx, stale); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale write must not restore deleted requirement: %v", err)
	}
	if _, err := m.FindOneForUpdate(ctx, row.Id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("repeat delete can lock removed row: %v", err)
	}
	var title, actor string
	var deleted bool
	if err := tx.QueryRow("SELECT title, updated_by, deleted_at IS NOT NULL FROM pg_temp.requirements WHERE id=$1", row.Id).Scan(&title, &actor, &deleted); err != nil {
		t.Fatal(err)
	}
	if !deleted || title != "Before deletion" || actor != "admin-1" {
		t.Fatalf("history changed: %q %q %v", title, actor, deleted)
	}
}
