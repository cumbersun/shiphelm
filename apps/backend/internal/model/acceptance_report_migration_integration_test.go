package model

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

// REQ5210_TEST_DSN must point to an empty, disposable PostgreSQL database.
// It verifies that the REQ-5210 bootstrap and migrations are repeatable and
// seed the report snapshot/template contract.
func TestAcceptanceReportMigrationsIntegration(t *testing.T) {
	dsn := os.Getenv("REQ5210_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ5210_TEST_DSN not configured")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	schema := `
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE users(id uuid PRIMARY KEY);
CREATE TABLE requirements(id uuid PRIMARY KEY);
CREATE TABLE work_items(
  id uuid PRIMARY KEY, requirement_id uuid NOT NULL, requirement_node_id uuid NOT NULL,
  work_item_type text NOT NULL, title text NOT NULL,
  deleted_at timestamptz, updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE task_artifacts(id uuid PRIMARY KEY);
CREATE TABLE bugs(id uuid PRIMARY KEY);
`
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	bootstrap, err := os.ReadFile("../../sql/bootstrap/acceptance_report_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = db.Exec(string(bootstrap)); err != nil {
			t.Fatalf("bootstrap run %d: %v", i+1, err)
		}
	}

	newTables, err := os.ReadFile("../../sql/migrations/20260930_create_acceptance_report_tables.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = db.Exec(string(newTables)); err != nil {
			t.Fatalf("new-table migration run %d: %v", i+1, err)
		}
	}
	singleReportMigration, err := os.ReadFile("../../sql/migrations/20261009_acceptance_report_single_report_per_work_item.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = db.Exec(string(singleReportMigration)); err != nil {
			t.Fatalf("single-report migration run %d: %v", i+1, err)
		}
	}
	submittedContentMigration, err := os.ReadFile("../../sql/migrations/20261014_acceptance_report_submitted_content.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = db.Exec(string(submittedContentMigration)); err != nil {
			t.Fatalf("submitted-content migration run %d: %v", i+1, err)
		}
	}
	var originalColumnCount int
	if err = db.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'work_item_acceptance_reports'`).Scan(&originalColumnCount); err != nil {
		t.Fatal(err)
	}
	environmentMigration, err := os.ReadFile("../../sql/migrations/20261022_req7193_environment_acceptance.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = db.Exec(string(environmentMigration)); err != nil {
			t.Fatalf("environment migration run %d: %v", i+1, err)
		}
	}
	var currentColumnCount, environmentTableCount int
	if err = db.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'work_item_acceptance_reports'`).Scan(&currentColumnCount); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename = 'work_item_environment_acceptances'`).Scan(&environmentTableCount); err != nil {
		t.Fatal(err)
	}
	if currentColumnCount != originalColumnCount || environmentTableCount != 1 {
		t.Fatalf("old report schema changed or new table missing: old=%d new=%d table=%d", originalColumnCount, currentColumnCount, environmentTableCount)
	}

	const (
		requirementID = "11111111-1111-4111-8111-111111111111"
	)

	var templateCount, checklistItems int
	if err = db.QueryRow(`SELECT count(*), jsonb_array_length(content->'groups') FROM acceptance_checklist_templates WHERE version = 1 GROUP BY content`).Scan(&templateCount, &checklistItems); err != nil {
		t.Fatal(err)
	}
	if templateCount != 1 || checklistItems != 5 {
		t.Fatalf("unexpected seeded template: count=%d groups=%d", templateCount, checklistItems)
	}

	var tableCount int
	if err = db.QueryRow(`SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename IN ('acceptance_checklist_templates', 'work_item_acceptance_reports', 'work_item_acceptance_report_bugs')`).Scan(&tableCount); err != nil {
		t.Fatal(err)
	}
	if tableCount != 3 {
		t.Fatalf("acceptance report tables missing: %d", tableCount)
	}

	var uniqueWorkItemCount int
	if err = db.QueryRow(`SELECT count(*) FROM pg_constraint WHERE conrelid = 'public.work_item_acceptance_reports'::regclass AND conname = 'work_item_acceptance_reports_work_item_key'`).Scan(&uniqueWorkItemCount); err != nil {
		t.Fatal(err)
	}
	if uniqueWorkItemCount != 1 {
		t.Fatalf("work item unique constraint missing: %d", uniqueWorkItemCount)
	}

	var submittedContentColumnCount int
	if err = db.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'work_item_acceptance_reports' AND column_name = 'last_submitted_content'`).Scan(&submittedContentColumnCount); err != nil {
		t.Fatal(err)
	}
	if submittedContentColumnCount != 1 {
		t.Fatalf("submitted content snapshot column missing: %d", submittedContentColumnCount)
	}
}
