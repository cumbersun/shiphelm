package model

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// Only a connection-local temporary table is mutated. Existing views are untouched.
func TestQueryViewFixedColumnsPostgres(t *testing.T) {
	file := os.Getenv("QUERY_VIEW_TEST_ENV_FILE")
	if file == "" {
		t.Skip("set QUERY_VIEW_TEST_ENV_FILE for PostgreSQL contract test")
	}
	env, err := godotenv.Read(file)
	if err != nil {
		t.Fatal("cannot load integration environment")
	}
	username := env["POSTGRES_USER"]
	if username == "" {
		username = env["POSTGRES_USERNAME"]
	}
	u := url.URL{Scheme: "postgres", Host: env["POSTGRES_HOST"] + ":" + env["POSTGRES_PORT"], Path: env["POSTGRES_DB"], User: url.UserPassword(username, env["POSTGRES_PASSWORD"])}
	u.RawQuery = "sslmode=disable"
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal("cannot open integration connection")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal("cannot connect to integration database")
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `create temporary table query_views_pinning_test (
        id text primary key, name text, entity text, scope text, visibility text, space_id text,
        filter jsonb, group_by jsonb, sort jsonb, columns jsonb, page_size int,
        created_by text, created_at timestamptz, updated_at timestamptz, deleted_at timestamptz
    ) on commit drop`)
	if err != nil {
		t.Fatal(err)
	}
	// Same additive migration, against the isolated table; also check idempotence.
	for i := 0; i < 2; i++ {
		if _, err = tx.ExecContext(ctx, `alter table pg_temp.query_views_pinning_test add column if not exists fixed_left jsonb not null default 'null'::jsonb`); err != nil {
			t.Fatal(err)
		}
	}
	conn := sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))
	m := &defaultQueryViewModel{conn: conn, table: `"pg_temp"."query_views_pinning_test"`}
	row := &QueryView{Id: "pin-test", Name: "test", Entity: "requirement", Scope: "personal", Visibility: "custom", Filter: "{}", GroupBy: "[]", Sort: "[]", Columns: `["title","status"]`, PageSize: 20, CreatedBy: "test", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if _, err = m.Insert(ctx, row); err != nil {
		t.Fatal(err)
	}
	loaded, err := m.FindOne(ctx, row.Id)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.FixedLeft != "null" {
		t.Fatalf("legacy: %s", loaded.FixedLeft)
	}
	for _, pins := range []string{`["title", "status"]`, `[]`} {
		loaded.FixedLeft = pins
		if _, err = m.Update(ctx, loaded); err != nil {
			t.Fatal(err)
		}
		got, err := m.FindOne(ctx, row.Id)
		if err != nil {
			t.Fatal(err)
		}
		if got.FixedLeft != pins {
			t.Fatalf("roundtrip: %s want %s", got.FixedLeft, pins)
		}
		// Transactional save path uses the same persisted property.
		if err = updateQueryViewWithConn(ctx, conn, m.table, got); err != nil {
			t.Fatal(err)
		}
	}
	row.Id = "copy"
	row.FixedLeft = `[]`
	if err = insertQueryViewWithConn(ctx, conn, m.table, row); err != nil {
		t.Fatal(err)
	}
}
