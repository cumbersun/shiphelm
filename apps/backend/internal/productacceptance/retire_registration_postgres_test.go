package productacceptance

import (
	"context"
	"os"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRetiredQueuesDoNotBreakDiagnosticsPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("disposable acceptance fixture required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec(`ALTER TABLE product_acceptance_source_changes RENAME TO retired_source_changes_probe; ALTER TABLE product_acceptance_identity_changes RENAME TO retired_identity_changes_probe`).Error; err != nil {
		t.Fatal(err)
	}
	store := NewStore(tx)
	page, err := store.Diagnostics(context.Background(), ManagementActor{UserID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", CanManage: true}, DiagnosticsQuery{})
	if err != nil {
		t.Fatal("active diagnostics depend on retired queues", err)
	}
	for _, row := range page.Entries {
		if row.Kind == "source_change" || row.Kind == "identity_change" {
			t.Fatal("retired diagnostic returned", row.Kind)
		}
	}
	issues, err := store.activeAlertIssues(context.Background(), AlertScope{Environment: "retirement-probe", PolicyKey: "weekly-v1"})
	if err != nil {
		t.Fatal("active alerts depend on retired queues", err)
	}
	for _, row := range issues {
		if row.Kind == "source_change" || row.Kind == "identity_change" {
			t.Fatal("retired alert returned", row.Kind)
		}
	}
}

func TestRetireAcceptanceRegistrationPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_RETIRE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires empty disposable PostgreSQL database")
	}
	body, err := os.ReadFile("../../sql/migrations/20261105_retire_product_acceptance_change_registration.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_retire_") {
		t.Fatal("disposable retirement database required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(q string) {
		t.Helper()
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE users(id uuid PRIMARY KEY); CREATE TABLE requirements(id uuid PRIMARY KEY);
CREATE TABLE product_acceptance_identity_changes(user_id uuid PRIMARY KEY,revision bigint);
CREATE TABLE product_acceptance_source_changes(requirement_id uuid PRIMARY KEY,revision bigint);
INSERT INTO product_acceptance_identity_changes VALUES ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',7);
INSERT INTO product_acceptance_source_changes VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',9);
CREATE FUNCTION product_acceptance_enqueue_identity(uuid) RETURNS void LANGUAGE sql AS 'SELECT NULL::void';
CREATE FUNCTION product_acceptance_enqueue_source(uuid) RETURNS void LANGUAGE sql AS 'SELECT NULL::void';
CREATE FUNCTION product_acceptance_capture_identity() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO product_acceptance_identity_changes VALUES (NEW.id,1); RETURN NEW; END $$;
CREATE FUNCTION product_acceptance_capture_source() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO product_acceptance_source_changes VALUES (NEW.id,1); RETURN NEW; END $$;
CREATE TRIGGER trg_acceptance_identity BEFORE INSERT ON users FOR EACH ROW EXECUTE FUNCTION product_acceptance_capture_identity();
CREATE TRIGGER trg_acceptance_source BEFORE INSERT ON requirements FOR EACH ROW EXECUTE FUNCTION product_acceptance_capture_source();
CREATE TABLE ordinary_events(id uuid);
CREATE FUNCTION ordinary_user_hook() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO ordinary_events VALUES (NEW.id); RETURN NEW; END $$;
CREATE TRIGGER ordinary_user_hook AFTER INSERT ON users FOR EACH ROW EXECUTE FUNCTION ordinary_user_hook();`)
	// Keep the file's statements inside this test's rollback transaction.
	sql := strings.ReplaceAll(strings.ReplaceAll(string(body), "BEGIN;", ""), "COMMIT;", "")
	exec(sql)
	exec(sql)
	exec(`INSERT INTO users VALUES ('cccccccc-cccc-4ccc-8ccc-cccccccccccc'); INSERT INTO requirements VALUES ('dddddddd-dddd-4ddd-8ddd-dddddddddddd')`)
	var passed bool
	err = tx.Raw(`SELECT
 (SELECT count(*)=1 AND min(revision)=7 FROM product_acceptance_identity_changes)
 AND (SELECT count(*)=1 AND min(revision)=9 FROM product_acceptance_source_changes)
 AND (SELECT count(*)=1 FROM ordinary_events)
 AND NOT EXISTS(SELECT 1 FROM pg_trigger t JOIN pg_proc p ON p.oid=t.tgfoid WHERE p.proname IN ('product_acceptance_capture_identity','product_acceptance_capture_source'))
 AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proname IN ('product_acceptance_capture_identity','product_acceptance_capture_source','product_acceptance_enqueue_identity','product_acceptance_enqueue_source'))`).Scan(&passed).Error
	if err != nil || !passed {
		t.Fatal("registration survived, history changed, or ordinary trigger affected", passed, err)
	}
}
