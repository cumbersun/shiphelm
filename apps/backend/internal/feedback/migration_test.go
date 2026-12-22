package feedback

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

// Run only against the disposable REQ-4364 database, never a business database.
func TestMigrationConstraints(t *testing.T) {
	migration, err := os.ReadFile("../../sql/migrations/add_feedback_center.sql")
	if err != nil {
		t.Fatal(err)
	}
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("FEEDBACK_TEST_DSN is required for PostgreSQL integration")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err := db.QueryRow("SELECT current_database()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "req4364_tests" {
		t.Fatal("refusing to reset non-test database")
	}
	fixture := `DROP SCHEMA public CASCADE; CREATE SCHEMA public;
	CREATE TABLE public.users (id UUID PRIMARY KEY);
	CREATE TABLE public.spaces (id UUID PRIMARY KEY);
	CREATE TABLE public.requirements (id UUID PRIMARY KEY);
	CREATE TABLE public.bugs (id UUID PRIMARY KEY);
	CREATE TABLE public.business (id UUID PRIMARY KEY);
	CREATE TABLE public.storage_objects (id UUID PRIMARY KEY, provider TEXT NOT NULL DEFAULT 's3', bucket TEXT NOT NULL DEFAULT 'test', object_key TEXT NOT NULL DEFAULT '', region TEXT, content_type TEXT, size_bytes BIGINT, checksum TEXT, status TEXT NOT NULL DEFAULT 'DRAFT', created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), created_by TEXT, updated_by TEXT, deleted_at TIMESTAMPTZ, extra JSONB NOT NULL DEFAULT '{}');
	CREATE TABLE public.attachments (id UUID PRIMARY KEY, entity_type TEXT NOT NULL, entity_id UUID NOT NULL, file_url TEXT NOT NULL, file_name TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now());
	CREATE TABLE public.audit_logs (id UUID PRIMARY KEY DEFAULT gen_random_uuid(), resource_type TEXT NOT NULL, resource_id UUID, action_type TEXT NOT NULL, actor_id UUID, prev_state JSONB NOT NULL DEFAULT '{}', context JSONB NOT NULL DEFAULT '{}', created_at TIMESTAMPTZ NOT NULL DEFAULT now());
	INSERT INTO public.users VALUES ('00000000-0000-0000-0000-000000000001');
	INSERT INTO public.spaces VALUES ('00000000-0000-0000-0000-000000000002');
	INSERT INTO public.requirements VALUES ('00000000-0000-0000-0000-000000000003');
	INSERT INTO public.bugs VALUES ('00000000-0000-0000-0000-000000000004');
	INSERT INTO public.storage_objects (id) VALUES ('00000000-0000-0000-0000-000000000005');`
	if _, err := db.Exec(fixture); err != nil {
		t.Fatal(err)
	}
	outbox, err := os.ReadFile("../../sql/migrations/add_activity_outbox.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(outbox)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := db.Exec(string(migration)); err != nil {
			t.Fatalf("migration pass %d: %v", i, err)
		}
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const ticket = "00000000-0000-0000-0000-000000000006"
	if _, err := db.Exec(`INSERT INTO feedback_tickets (id,feedback_no,space_id,feedback_type,title,description,created_by,updated_by) VALUES ($1,'FB-fixture','00000000-0000-0000-0000-000000000002','suggestion','建议','描述',$2,$2)`, ticket, actor); err != nil {
		t.Fatal(err)
	}
	reject := func(t *testing.T, query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err == nil {
			t.Fatalf("constraint accepted invalid data: %s", query)
		}
	}
	accept := func(t *testing.T, query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("link targets and active uniqueness", func(t *testing.T) {
		reject(t, `INSERT INTO feedback_links (feedback_id,created_by) VALUES ($1,$2)`, ticket, actor)
		reject(t, `INSERT INTO feedback_links (feedback_id,requirement_id,bug_id,created_by) VALUES ($1,'00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000004',$2)`, ticket, actor)
		reject(t, `INSERT INTO feedback_links (feedback_id,requirement_id,created_by) VALUES ($1,'00000000-0000-0000-0000-000000000099',$2)`, ticket, actor)
		accept(t, `INSERT INTO feedback_links (feedback_id,requirement_id,created_by) VALUES ($1,'00000000-0000-0000-0000-000000000003',$2)`, ticket, actor)
		reject(t, `INSERT INTO feedback_links (feedback_id,requirement_id,created_by) VALUES ($1,'00000000-0000-0000-0000-000000000003',$2)`, ticket, actor)
		accept(t, `UPDATE feedback_links SET deleted_at=now(),deleted_by=$2 WHERE feedback_id=$1`, ticket, actor)
		accept(t, `INSERT INTO feedback_links (feedback_id,requirement_id,created_by) VALUES ($1,'00000000-0000-0000-0000-000000000003',$2)`, ticket, actor)
	})
	t.Run("node instances keep immutable history", func(t *testing.T) {
		query := `INSERT INTO feedback_node_submissions (feedback_id,module_key,action,submitted_by,cycle_no,node_attempt,submitted_version,snapshot,operation_id) VALUES ($1,'suggestionEvaluation','submit_processing',$2,1,$3,$4,'{"data":{"reply":"结果"}}','operation')`
		accept(t, query, ticket, actor, 2, 3)
		reject(t, query, ticket, actor, 2, 4)
		accept(t, query, ticket, actor, 4, 6)
		var count int
		if err := db.QueryRow(`SELECT count(*) FROM feedback_node_submissions WHERE feedback_id=$1`, ticket).Scan(&count); err != nil || count != 2 {
			t.Fatalf("history: count=%d err=%v", count, err)
		}
		reject(t, `UPDATE feedback_node_submissions SET snapshot='{}' WHERE feedback_id=$1`, ticket)
		reject(t, `DELETE FROM feedback_node_submissions WHERE feedback_id=$1`, ticket)
	})
	t.Run("receipt scope and legacy audit compatibility", func(t *testing.T) {
		query := `INSERT INTO audit_logs (resource_type,resource_id,action_type,actor_id,context) VALUES ($1,$2,'create',$3,$4)`
		context := `{"recordKind":"feedback_mutation","idempotencyKey":"stable-key"}`
		accept(t, query, "FEEDBACK", ticket, actor, context)
		reject(t, query, "FEEDBACK", ticket, actor, context)
		reject(t, query, "FEEDBACK", ticket, nil, context)
		reject(t, query, "FEEDBACK", ticket, actor, `{"recordKind":"feedback_mutation"}`)
		reject(t, query, "FEEDBACK", ticket, actor, `{"recordKind":"feedback_mutation","idempotencyKey":" "}`)
		accept(t, query, "FEEDBACK", ticket, actor, `{}`)
		accept(t, query, "REQUIREMENT", ticket, actor, context)
		accept(t, query, "REQUIREMENT", ticket, actor, context)
		reject(t, `UPDATE audit_logs SET context='{}' WHERE resource_type='FEEDBACK' AND context->>'recordKind'='feedback_mutation'`)
		reject(t, `DELETE FROM audit_logs WHERE resource_type='FEEDBACK' AND context->>'recordKind'='feedback_mutation'`)
		accept(t, `UPDATE audit_logs SET action_type='ordinary-save' WHERE resource_type='REQUIREMENT'`)
		accept(t, `DELETE FROM audit_logs WHERE resource_type='REQUIREMENT'`)
	})
	t.Run("legacy URL attachments and feedback requirements", func(t *testing.T) {
		query := `INSERT INTO attachments (id,entity_type,entity_id,file_url,file_name) VALUES (gen_random_uuid(),$1,$2,'https://old.example/file','旧附件')`
		accept(t, query, "requirement", ticket)
		reject(t, query, "feedback", ticket)
		bound := `INSERT INTO attachments (id,entity_type,entity_id,file_url,file_name,storage_object_id,module_key,created_by) VALUES (gen_random_uuid(),'feedback',$1,'','新附件','00000000-0000-0000-0000-000000000005','description',$2)`
		accept(t, bound, ticket, actor)
		reject(t, bound, ticket, actor)
		accept(t, `UPDATE attachments SET deleted_at=now(),deleted_by=$2 WHERE entity_type='feedback' AND entity_id=$1`, ticket, actor)
		accept(t, bound, ticket, actor)
	})
	var businessTables int
	if err := db.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name LIKE 'feedback_%'`).Scan(&businessTables); err != nil || businessTables != 4 {
		t.Fatalf("expected four business tables, got %d: %v", businessTables, err)
	}
	if strings.Contains(string(migration), "feedback_action_records") {
		t.Fatal("receipts must use existing audit_logs")
	}
}
