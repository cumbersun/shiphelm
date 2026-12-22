package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestDropLegacyAgentWorkflowTablesPostgres(t *testing.T) {
	rawDSN := os.Getenv("WORKFLOW_CLEANUP_TEST_DSN")
	if rawDSN == "" {
		t.Skip("WORKFLOW_CLEANUP_TEST_DSN is not set")
	}
	migration, err := os.ReadFile(legacyAgentWorkflowCleanupMigration)
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []string{"all populated", "partial with FK cycle", "legacy tables absent", "empty database"} {
		t.Run(fixture, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			conn := workflowCleanupDatabase(t, ctx, rawDSN)
			before := map[string]string{}
			if fixture != "empty database" {
				workflowCleanupFixtures(t, ctx, conn, true, true)
				before = legacyAgentWorkflowPreservedRows(t, ctx, conn)
				if fixture != "legacy tables absent" {
					legacyAgentWorkflowFixtures(t, ctx, conn)
					if fixture == "partial with FK cycle" {
						// Retain the authentic definitions/versions cycle after a partial prior cleanup.
						workflowCleanupExec(t, ctx, conn, `DROP TABLE public.workflow_active_edges, public.workflow_agent_messages,
public.workflow_attempts, public.workflow_bind_tokens, public.workflow_bindings, public.workflow_checks,
public.workflow_gateway_leases, public.workflow_node_runs, public.workflow_result_artifacts,
public.workflow_results, public.workflow_run_events, public.workflow_runs`)
					}
				}
			}
			for attempt := 1; attempt <= 2; attempt++ {
				if _, err := conn.ExecContext(ctx, string(migration)); err != nil {
					t.Fatalf("cleanup attempt %d: %v", attempt, err)
				}
				for _, table := range legacyAgentWorkflowTables {
					var absent bool
					if err := conn.QueryRowContext(ctx, `SELECT to_regclass($1) IS NULL`, "public."+table).Scan(&absent); err != nil || !absent {
						t.Fatalf("legacy table %s survived attempt %d: %v", table, attempt, err)
					}
				}
				if fixture == "empty database" {
					var count int
					if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema='public'`).Scan(&count); err != nil || count != 0 {
						t.Fatalf("cleanup changed an empty database: count=%d err=%v", count, err)
					}
				} else {
					workflowCleanupAssertRows(t, before, legacyAgentWorkflowPreservedRows(t, ctx, conn))
				}
			}
		})
	}
	for _, table := range []string{"workflow_definitions", "workflow_gateway_leases"} {
		for _, dependency := range []string{"foreign key", "view"} {
			t.Run(table+" blocked by "+dependency, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				conn := workflowCleanupDatabase(t, ctx, rawDSN)
				workflowCleanupFixtures(t, ctx, conn, true, true)
				legacyAgentWorkflowFixtures(t, ctx, conn)
				if dependency == "foreign key" {
					workflowCleanupExec(t, ctx, conn, fmt.Sprintf(`CREATE TABLE public.legacy_workflow_consumer (id uuid PRIMARY KEY, legacy_id uuid REFERENCES public.%s(id));
INSERT INTO public.legacy_workflow_consumer SELECT gen_random_uuid(), id FROM public.%s`, table, table))
				} else {
					workflowCleanupExec(t, ctx, conn, fmt.Sprintf(`CREATE VIEW public.legacy_workflow_consumer AS SELECT * FROM public.%s`, table))
				}
				before := legacyAgentWorkflowPreservedRows(t, ctx, conn)
				legacyTables := append(append([]string{}, legacyAgentWorkflowTables...), "legacy_workflow_consumer")
				legacyBefore := legacyAgentWorkflowRows(t, ctx, conn, legacyTables)
				_, err := conn.ExecContext(ctx, string(migration))
				var pgErr *pq.Error
				if !errors.As(err, &pgErr) || pgErr.Code != "2BP01" {
					t.Fatalf("expected dependent_objects_still_exist, got %v", err)
				}
				workflowCleanupExec(t, ctx, conn, "ROLLBACK")
				workflowCleanupAssertRows(t, before, legacyAgentWorkflowPreservedRows(t, ctx, conn))
				workflowCleanupAssertRows(t, legacyBefore, legacyAgentWorkflowRows(t, ctx, conn, legacyTables))
			})
		}
	}
}

func legacyAgentWorkflowFixtures(t *testing.T, ctx context.Context, conn *sql.Conn) {
	t.Helper()
	ddl, err := os.ReadFile("testdata/legacy_agent_workflow.sql")
	if err != nil {
		t.Fatal(err)
	}
	workflowCleanupExec(t, ctx, conn, string(ddl))
	workflowCleanupExec(t, ctx, conn, `
INSERT INTO public.workflow_definitions (id,name,scope_type,owner_id,draft_graph,status)
SELECT '80000000-0000-0000-0000-000000000001','旧执行流程','personal',owner_user_id,graph,'draft' FROM public.workflows;
INSERT INTO public.workflow_versions (id,workflow_id,version,graph,checksum,published_by,status)
SELECT '80000000-0000-0000-0000-000000000002',id,'1.0.0',draft_graph,repeat('a',64),owner_id,'active' FROM public.workflow_definitions;
UPDATE public.workflow_definitions SET current_version_id='80000000-0000-0000-0000-000000000002',status='published';
INSERT INTO public.workflow_bindings (id,workflow_id,workflow_version_id,scope_type,created_by,is_default)
VALUES ('80000000-0000-0000-0000-000000000003','80000000-0000-0000-0000-000000000001','80000000-0000-0000-0000-000000000002','personal','11111111-1111-1111-1111-111111111111',true);
INSERT INTO public.workflow_runs (id,work_item_id,workflow_id,version_id,name,status,executor_id,provider)
VALUES ('80000000-0000-0000-0000-000000000004','90000000-0000-0000-0000-000000000001','80000000-0000-0000-0000-000000000001','80000000-0000-0000-0000-000000000002','旧运行','completed','11111111-1111-1111-1111-111111111111','codex');
INSERT INTO public.workflow_node_runs (id,run_id,node_key,node_type,status,activated,current_attempt)
VALUES ('80000000-0000-0000-0000-000000000005','80000000-0000-0000-0000-000000000004','design','agent','completed',true,1);
INSERT INTO public.workflow_active_edges (run_id,from_node_key,to_node_key)
VALUES ('80000000-0000-0000-0000-000000000004','design','end');
INSERT INTO public.workflow_attempts (id,run_id,node_run_id,attempt_no,executor_id,provider,result_token_hash,status,draft_result_text)
VALUES ('80000000-0000-0000-0000-000000000006','80000000-0000-0000-0000-000000000004','80000000-0000-0000-0000-000000000005',1,'11111111-1111-1111-1111-111111111111','codex','test-result-token-hash','completed','旧草稿');
INSERT INTO public.workflow_bind_tokens (id,run_id,executor_id,token_hash,expires_at)
VALUES ('80000000-0000-0000-0000-000000000007','80000000-0000-0000-0000-000000000004','11111111-1111-1111-1111-111111111111','test-bind-token-hash','2026-08-27T00:00:00Z');
INSERT INTO public.workflow_results (id,run_id,node_run_id,attempt_id,result_text,submitted_by,idempotency_key)
VALUES ('80000000-0000-0000-0000-000000000008','80000000-0000-0000-0000-000000000004','80000000-0000-0000-0000-000000000005','80000000-0000-0000-0000-000000000006','旧产物结果','11111111-1111-1111-1111-111111111111','test-result-key');
INSERT INTO public.workflow_result_artifacts (result_id,artifact_id)
VALUES ('80000000-0000-0000-0000-000000000008','90000000-0000-0000-0000-000000000002');
INSERT INTO public.workflow_checks (id,run_id,node_run_id,checker_id,decision,comment)
VALUES ('80000000-0000-0000-0000-000000000009','80000000-0000-0000-0000-000000000004','80000000-0000-0000-0000-000000000005','11111111-1111-1111-1111-111111111111','approved','旧人工确认');
INSERT INTO public.workflow_run_events (id,run_id,event_type,node_run_id,actor_id,payload)
VALUES ('80000000-0000-0000-0000-000000000010','80000000-0000-0000-0000-000000000004','RUN_COMPLETED','80000000-0000-0000-0000-000000000005','11111111-1111-1111-1111-111111111111','{"historical":true}');
INSERT INTO public.workflow_gateway_leases (id,run_id,executor_id,device_id,workspace_fingerprint,lease_token_hash,expires_at)
VALUES ('80000000-0000-0000-0000-000000000011','80000000-0000-0000-0000-000000000004','11111111-1111-1111-1111-111111111111','legacy-device','legacy-workspace','test-lease-token-hash','2026-08-27T00:00:00Z');
INSERT INTO public.workflow_agent_messages (id,run_id,node_run_id,attempt_id,role,kind,content)
VALUES ('80000000-0000-0000-0000-000000000012','80000000-0000-0000-0000-000000000004','80000000-0000-0000-0000-000000000005','80000000-0000-0000-0000-000000000006','assistant','result','旧对话结果');
`)
	for table, snapshot := range legacyAgentWorkflowRows(t, ctx, conn, legacyAgentWorkflowTables) {
		if snapshot == "[]" {
			t.Fatalf("legacy fixture must populate %s", table)
		}
	}
	var cycle int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM pg_constraint WHERE contype='f' AND
((conrelid='public.workflow_definitions'::regclass AND confrelid='public.workflow_versions'::regclass) OR
(conrelid='public.workflow_versions'::regclass AND confrelid='public.workflow_definitions'::regclass))`).Scan(&cycle); err != nil || cycle != 2 {
		t.Fatalf("legacy fixture must contain the real definitions/versions FK cycle: count=%d err=%v", cycle, err)
	}
}

func legacyAgentWorkflowPreservedRows(t *testing.T, ctx context.Context, conn *sql.Conn) map[string]string {
	t.Helper()
	rows := workflowCleanupPreservedRows(t, ctx, conn)
	for table, snapshot := range workflowCleanupRows(t, ctx, conn, []string{"agent_field_bindings", "field_proposals"}) {
		rows[table] = snapshot
	}
	return rows
}

func legacyAgentWorkflowRows(t *testing.T, ctx context.Context, conn *sql.Conn, tables []string) map[string]string {
	t.Helper()
	rows := make(map[string]string, len(tables))
	for _, table := range tables {
		// The historical edges/artifact tables have composite keys, not id columns.
		query := fmt.Sprintf(`SELECT COALESCE(jsonb_agg(to_jsonb(row) ORDER BY to_jsonb(row)::text), '[]'::jsonb)::text FROM public.%s row`, table)
		var snapshot string
		if err := conn.QueryRowContext(ctx, query).Scan(&snapshot); err != nil {
			t.Fatalf("snapshot %s: %v", table, err)
		}
		rows[table] = snapshot
	}
	return rows
}
