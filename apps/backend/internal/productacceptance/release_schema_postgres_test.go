package productacceptance

import (
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

func TestFreshReleaseSchemaPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_RELEASE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires an empty disposable PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err = db.QueryRow(`SELECT current_database()`).Scan(&name); err != nil || !strings.HasPrefix(name, "product_acceptance_release_") {
		t.Fatal("disposable release database required", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	exec := func(q string) {
		t.Helper()
		if _, err := tx.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE missions(id uuid PRIMARY KEY,status text NOT NULL DEFAULT 'pending',CONSTRAINT chk_missions_status CHECK(status IN ('pending','in_progress','completed')));
 INSERT INTO missions VALUES ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','pending');
 CREATE TABLE work_item_acceptance_reports(id uuid PRIMARY KEY);
 CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id text,deleted_at timestamptz);
 CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,deleted_at timestamptz);
 CREATE TABLE users(id uuid PRIMARY KEY);
 CREATE TABLE permission_items(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),item_key text UNIQUE,name text,api_path text,http_method text,resource_type text,operation_type text,description text,deleted_at timestamptz,updated_at timestamptz);
 CREATE TABLE permission_group_items(permission_item_id uuid,deleted_at timestamptz,updated_at timestamptz);
 CREATE TABLE audit_rules(method text,path_pattern text,enabled boolean,resource_type text,action_type text,description text,priority int,field_extractors jsonb,display_fields jsonb,prev_state_config jsonb,updated_at timestamptz,UNIQUE(method,path_pattern));
 CREATE TABLE activity_outbox(id uuid PRIMARY KEY,operation_id varchar(128) NOT NULL,event_payload jsonb NOT NULL,status varchar(32) NOT NULL DEFAULT 'pending',retry_count integer NOT NULL DEFAULT 0,next_retry_at timestamptz NOT NULL DEFAULT now(),last_error text,created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now());
 CREATE TABLE ordinary_events(id uuid);
 CREATE FUNCTION ordinary_user_hook() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO ordinary_events VALUES (NEW.id); RETURN NEW; END $$;
 CREATE TRIGGER ordinary_user_hook AFTER INSERT ON users FOR EACH ROW EXECUTE FUNCTION ordinary_user_hook();`)
	body, err := os.ReadFile("../../sql/releases/REQ-5263-preproduction/01_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	// The test owns the rollback transaction; preserve inner PL/pgSQL blocks.
	migration := regexp.MustCompile(`(?m)^(BEGIN;|COMMIT;)\s*$`).ReplaceAllString(string(body), "")
	exec(migration)
	exec(migration)
	var missionVersionColumns int
	if err := tx.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='missions' AND column_name='mission_version'`).Scan(&missionVersionColumns); err != nil || missionVersionColumns != 0 {
		t.Fatalf("fresh schema still requires mission_version: %d %v", missionVersionColumns, err)
	}
	upgrade, err := os.ReadFile("../../sql/migrations/20261105_product_acceptance_batch_pool.sql")
	if err != nil {
		t.Fatal(err)
	}
	upgradeSQL := regexp.MustCompile(`(?m)^(BEGIN;|COMMIT;)\s*$`).ReplaceAllString(string(upgrade), "")
	exec(upgradeSQL)
	exec(upgradeSQL)

	releaseSQL := func(name string) string {
		t.Helper()
		body, err := os.ReadFile("../../sql/releases/REQ-5263-preproduction/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return regexp.MustCompile(`(?m)^(BEGIN;|COMMIT;)\s*$`).ReplaceAllString(string(body), "")
	}
	exec(releaseSQL("00_precheck.sql"))
	postcheck := releaseSQL("03_postcheck.sql")
	requirePostcheckFailure := func() {
		t.Helper()
		exec("SAVEPOINT incomplete_agent_readiness")
		_, err := tx.Exec(postcheck)
		if err == nil || !strings.Contains(err.Error(), "REQ-5263 Agent MCP metadata is incomplete or has independent grants") {
			t.Fatalf("postcheck did not reject incomplete Agent metadata: %v", err)
		}
		exec("ROLLBACK TO SAVEPOINT incomplete_agent_readiness")
		exec("RELEASE SAVEPOINT incomplete_agent_readiness")
	}
	requirePostcheckFailure()
	seed := releaseSQL("02_agent_permissions_and_audit.sql")
	exec(seed)
	exec(postcheck)
	exec(`INSERT INTO audit_rules(method,path_pattern,enabled,action_type)
 VALUES ('POST','/api/agent/missions/:id/legacy-action',true,'AGENT_MISSION_ACTION')`)
	exec(seed)
	requirePostcheckFailure()
	exec("UPDATE audit_rules SET enabled=false WHERE path_pattern='/api/agent/missions/:id/legacy-action'")
	exec(postcheck)
	exec("UPDATE audit_rules SET enabled=false WHERE action_type='AGENT_MISSION_ACTION'")
	requirePostcheckFailure()
	exec(seed)
	exec("INSERT INTO permission_group_items(permission_item_id) SELECT id FROM permission_items WHERE item_key='AGENT_MISSION_GET'")
	requirePostcheckFailure()
	exec(seed)
	exec(postcheck)
	var tables int
	if err := tx.QueryRow(`SELECT count(*) FROM pg_tables WHERE schemaname='public' AND (tablename LIKE 'product_acceptance_%' OR tablename LIKE 'mission_acceptance_%')`).Scan(&tables); err != nil || tables != 7 {
		t.Fatal("unexpected review tables", tables, err)
	}

	// JSON-backed notice receipts must retain the old non-null kind/state guard.
	for _, payload := range []string{`{"recipient_id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","state":"pending"}`, `{"recipient_id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","kind":"alert"}`} {
		exec(`SAVEPOINT invalid_notice`)
		_, err := tx.Exec(`INSERT INTO product_acceptance_action_receipts(id,receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action,response) VALUES ('cccccccc-cccc-4ccc-8ccc-cccccccccccc','notification','cccccccc-cccc-4ccc-8ccc-cccccccccccc','invalid-notice','hash','bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','operational_notice',$1::jsonb)`, payload)
		if err == nil {
			t.Fatal("notice constraints accepted missing kind/state", payload)
		}
		exec(`ROLLBACK TO SAVEPOINT invalid_notice`)
	}
	var absent bool
	if err := tx.QueryRow(`SELECT to_regclass('public.product_acceptance_rejected_objects') IS NULL
 AND to_regclass('public.product_acceptance_deliveries') IS NULL
 AND to_regclass('public.product_acceptance_candidates') IS NULL
 AND to_regclass('public.product_acceptance_candidate_revisions') IS NULL
 AND to_regclass('public.product_acceptance_policies') IS NULL
 AND to_regclass('public.product_acceptance_schedule_configuration') IS NULL
 AND to_regclass('public.product_acceptance_schedule_observations') IS NULL
 AND to_regclass('public.product_acceptance_missed_schedules') IS NULL
 AND to_regclass('public.product_acceptance_identity_changes') IS NULL
 AND to_regclass('public.product_acceptance_source_changes') IS NULL
 AND NOT EXISTS(SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public'
 AND p.proname IN ('product_acceptance_capture_identity','product_acceptance_capture_source','product_acceptance_enqueue_identity','product_acceptance_enqueue_source','product_acceptance_can_delete_test_run'))`).Scan(&absent); err != nil || !absent {
		t.Fatal("fresh schema contains retired registration or testbench objects", err)
	}
	var ordinary bool
	if err := tx.QueryRow(`SELECT task_type='normal' AND status='pending' FROM missions`).Scan(&ordinary); err != nil || !ordinary {
		t.Fatal("ordinary mission changed", err)
	}
	exec(`INSERT INTO users VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb')`)
	var events int
	if err := tx.QueryRow(`SELECT count(*) FROM ordinary_events`).Scan(&events); err != nil || events != 1 {
		t.Fatal("ordinary trigger changed", err)
	}
	var guards int
	if err := tx.QueryRow(`SELECT count(*) FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE NOT t.tgisinternal AND n.nspname='public' AND (c.relname LIKE 'product_acceptance_%' OR c.relname LIKE 'mission_acceptance_%')`).Scan(&guards); err != nil || guards != 0 {
		t.Fatal("production schema must not use review triggers", guards, err)
	}
	var triggerFunctions int
	if err := tx.QueryRow(`SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proname LIKE 'product_acceptance_%' AND p.prorettype='trigger'::regtype`).Scan(&triggerFunctions); err != nil || triggerFunctions != 0 {
		t.Fatal("production schema must not use trigger functions", triggerFunctions, err)
	}
	var columns int
	if err := tx.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='work_item_acceptance_reports' AND column_name IN ('last_submitted_version','last_submitted_bug_ids')`).Scan(&columns); err != nil || columns != 0 {
		t.Fatal("fresh schema must not add report provenance columns", columns, err)
	}
}

// The export is for installing review-owned tables without changing platform tables.
func TestNewTablesOnlySchemaPostgres(t *testing.T) {
	tx := compactTestTransaction(t)
	baseSignature := func() string {
		t.Helper()
		var signature string
		if err := tx.Raw(`SELECT jsonb_agg(to_jsonb(c) ORDER BY table_name,ordinal_position)::text FROM information_schema.columns c WHERE table_schema='public' AND table_name IN ('missions','work_items','requirement_nodes','work_item_acceptance_reports')`).Scan(&signature).Error; err != nil {
			t.Fatal(err)
		}
		return signature
	}
	before := baseSignature()
	var indexesBefore, indexesAfter int64
	if err := tx.Raw(`SELECT count(*) FROM pg_indexes WHERE schemaname='public' AND tablename IN ('missions','work_items','requirement_nodes','work_item_acceptance_reports')`).Scan(&indexesBefore).Error; err != nil {
		t.Fatal(err)
	}
	sql := compactSQL(t, "../../sql/releases/REQ-5263-preproduction/01_new_tables_only.sql")
	compactExec(t, tx, sql)
	compactExec(t, tx, sql)
	if after := baseSignature(); before != after {
		t.Fatal("new-tables export modified platform columns")
	}
	if err := tx.Raw(`SELECT count(*) FROM pg_indexes WHERE schemaname='public' AND tablename IN ('missions','work_items','requirement_nodes','work_item_acceptance_reports')`).Scan(&indexesAfter).Error; err != nil || indexesBefore != indexesAfter {
		t.Fatal("new-tables export modified platform indexes", err)
	}
	var count int64
	if err := tx.Raw(`SELECT count(*) FROM pg_tables WHERE schemaname='public' AND (tablename LIKE 'product_acceptance_%' OR tablename LIKE 'mission_acceptance_%')`).Scan(&count).Error; err != nil || count != 7 {
		t.Fatal("expected seven review tables", count, err)
	}
	for _, field := range []struct{ table, column string }{{"product_acceptance_runs", "reviewer_roster"}, {"product_acceptance_runs", "candidate_snapshot_complete"}, {"product_acceptance_selections", "effective_reviewer_id"}, {"product_acceptance_selections", "override_version"}} {
		if err := tx.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name=? AND column_name=?`, field.table, field.column).Scan(&count).Error; err != nil || count != 1 {
			t.Fatal("missing review column", field, err)
		}
	}
}

// Fresh installations define review-owned tables in their final form.
func TestFreshReleaseHasNoReviewUpgradeStatements(t *testing.T) {
	for _, name := range []string{"01_schema.sql", "01_new_tables_only.sql"} {
		body, err := os.ReadFile("../../sql/releases/REQ-5263-preproduction/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if regexp.MustCompile(`(?i)ALTER TABLE (?:IF EXISTS )?public\.(?:product_acceptance_|mission_acceptance_)`).Match(body) {
			t.Errorf("%s still contains review-table upgrade statements", name)
		}
	}
}
