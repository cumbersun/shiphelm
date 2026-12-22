package model

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

// REQ9756_TEST_DSN must name a disposable local database, not a shared environment.
func TestRequirementPriorityDefaultMigration(t *testing.T) {
	dsn := os.Getenv("REQ9756_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ9756_TEST_DSN not configured")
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
	if _, err = tx.Exec(`CREATE TABLE public.requirements(id text PRIMARY KEY, priority varchar(8) NOT NULL CHECK(priority IN ('P0','P1','P2','P3')));
 INSERT INTO public.requirements VALUES ('historical','P1');`); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/20261104_req9756_requirement_priority_default.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = tx.Exec(string(migration)); err != nil {
			t.Fatal(err)
		}
	}
	var priority string
	if err = tx.QueryRow(`INSERT INTO public.requirements(id) VALUES ('omitted') RETURNING priority`).Scan(&priority); err != nil || priority != "P2" {
		t.Fatalf("omitted priority=%q err=%v", priority, err)
	}
	if err = tx.QueryRow(`INSERT INTO public.requirements(id,priority) VALUES ('default',DEFAULT) RETURNING priority`).Scan(&priority); err != nil || priority != "P2" {
		t.Fatalf("DEFAULT priority=%q err=%v", priority, err)
	}
	for _, v := range []string{"P0", "P1", "P2", "P3"} {
		if err = tx.QueryRow(`INSERT INTO public.requirements VALUES ($1,$2) RETURNING priority`, v, v).Scan(&priority); err != nil || priority != v {
			t.Fatalf("explicit %s became %q: %v", v, priority, err)
		}
	}
	if err = tx.QueryRow(`SELECT priority FROM public.requirements WHERE id='historical'`).Scan(&priority); err != nil || priority != "P1" {
		t.Fatalf("historical value changed: %q %v", priority, err)
	}
	// Explicit NULL/empty/invalid input must not silently become a default or damage the transaction.
	for _, v := range []any{nil, "", "P4", "p2"} {
		if _, err = tx.Exec(`SAVEPOINT invalid_priority`); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(`INSERT INTO public.requirements VALUES ('invalid',$1)`, v); err == nil {
			t.Fatalf("accepted invalid priority %v", v)
		}
		if _, err = tx.Exec(`ROLLBACK TO SAVEPOINT invalid_priority`); err != nil {
			t.Fatal(err)
		}
	}
}
