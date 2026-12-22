package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// The DSN is for an isolated test server; every scenario creates its own database.
func TestDropWorkflowExecutionTablesPostgres(t *testing.T) {
	rawDSN := os.Getenv("WORKFLOW_CLEANUP_TEST_DSN")
	if rawDSN == "" {
		t.Skip("WORKFLOW_CLEANUP_TEST_DSN is not set")
	}
	migration, err := os.ReadFile(workflowExecutionCleanupMigration)
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		name                string
		bindings, proposals bool
	}{
		{"both legacy tables", true, true},
		{"only field proposals", false, true},
		{"only agent field bindings", true, false},
		{"neither legacy table", false, false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			conn := workflowCleanupDatabase(t, ctx, rawDSN)
			workflowCleanupFixtures(t, ctx, conn, fixture.bindings, fixture.proposals)
			before := workflowCleanupPreservedRows(t, ctx, conn)
			for attempt := 1; attempt <= 2; attempt++ {
				if _, err := conn.ExecContext(ctx, string(migration)); err != nil {
					t.Fatalf("cleanup attempt %d: %v", attempt, err)
				}
				for _, table := range []string{"field_proposals", "agent_field_bindings"} {
					var absent bool
					if err := conn.QueryRowContext(ctx, `SELECT to_regclass($1) IS NULL`, "public."+table).Scan(&absent); err != nil || !absent {
						t.Fatalf("legacy table %s survived attempt %d: %v", table, attempt, err)
					}
				}
				workflowCleanupAssertRows(t, before, workflowCleanupPreservedRows(t, ctx, conn))
			}
		})
	}
	for _, table := range []string{"field_proposals", "agent_field_bindings"} {
		for _, dependency := range []string{"foreign key", "view"} {
			t.Run(table+" blocked by "+dependency, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				conn := workflowCleanupDatabase(t, ctx, rawDSN)
				workflowCleanupFixtures(t, ctx, conn, true, true)
				if dependency == "foreign key" {
					workflowCleanupExec(t, ctx, conn, fmt.Sprintf(`CREATE TABLE public.workflow_cleanup_consumer (id uuid PRIMARY KEY, legacy_id uuid REFERENCES public.%s(id));
INSERT INTO public.workflow_cleanup_consumer SELECT gen_random_uuid(), id FROM public.%s;`, table, table))
				} else {
					workflowCleanupExec(t, ctx, conn, fmt.Sprintf(`CREATE VIEW public.workflow_cleanup_consumer AS SELECT * FROM public.%s`, table))
				}
				before := workflowCleanupPreservedRows(t, ctx, conn)
				legacyBefore := workflowCleanupRows(t, ctx, conn, []string{"field_proposals", "agent_field_bindings", "workflow_cleanup_consumer"})
				_, err := conn.ExecContext(ctx, string(migration))
				var pgErr *pq.Error
				if !errors.As(err, &pgErr) || pgErr.Code != "2BP01" {
					t.Fatalf("expected dependent_objects_still_exist, got %v", err)
				}
				// Failed explicit transactions remain aborted until rolled back.
				workflowCleanupExec(t, ctx, conn, "ROLLBACK")
				workflowCleanupAssertRows(t, before, workflowCleanupPreservedRows(t, ctx, conn))
				workflowCleanupAssertRows(t, legacyBefore, workflowCleanupRows(t, ctx, conn, []string{"field_proposals", "agent_field_bindings", "workflow_cleanup_consumer"}))
			})
		}
	}
}

func workflowCleanupDatabase(t *testing.T, ctx context.Context, rawDSN string) *sql.Conn {
	t.Helper()
	parsed, err := url.Parse(rawDSN)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		t.Fatal("test DSN must be a PostgreSQL URL")
	}
	admin, err := sql.Open("postgres", rawDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	name := "workflow_cleanup_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE "`+name+`"`); err != nil {
		t.Fatal(err)
	}
	var db *sql.DB
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
		}
		if _, err := admin.Exec(`DROP DATABASE "` + name + `"`); err != nil {
			t.Errorf("remove disposable test database: %v", err)
		}
	})
	parsed.Path = "/" + name
	db, err = sql.Open("postgres", parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func workflowCleanupFixtures(t *testing.T, ctx context.Context, conn *sql.Conn, bindings, proposals bool) {
	t.Helper()
	workflowCleanupExec(t, ctx, conn, `
CREATE TABLE public.users (id uuid PRIMARY KEY, username text NOT NULL);
CREATE TABLE public.business (id uuid PRIMARY KEY, name text NOT NULL);
CREATE TABLE public.agents (id uuid PRIMARY KEY, name text NOT NULL);
CREATE TABLE public.requirements (id uuid PRIMARY KEY, title text NOT NULL);
CREATE TABLE public.requirement_templates (id uuid PRIMARY KEY, name text NOT NULL);
CREATE TABLE public.requirement_template_nodes (id uuid PRIMARY KEY, title text NOT NULL);
INSERT INTO public.users VALUES ('11111111-1111-1111-1111-111111111111','配置所有者');
INSERT INTO public.business VALUES ('22222222-2222-2222-2222-222222222222','业务线');
INSERT INTO public.agents VALUES ('33333333-3333-3333-3333-333333333333','Agent');
INSERT INTO public.requirements VALUES ('44444444-4444-4444-4444-444444444444','已经确认的业务标题');
INSERT INTO public.requirement_templates VALUES ('55555555-5555-5555-5555-555555555555','需求流程');
INSERT INTO public.requirement_template_nodes VALUES ('66666666-6666-6666-6666-666666666666','方案设计');
`)
	configurationMigration, err := os.ReadFile("add_workflows.sql")
	if err != nil {
		t.Fatal(err)
	}
	workflowCleanupExec(t, ctx, conn, string(configurationMigration))
	const graph = `{"nodes":[{"id":"start","type":"start"},{"id":"design","type":"agent","agentId":"33333333-3333-3333-3333-333333333333","outputTypes":["FORM","TEXT"],"outputs":[{"id":"report","type":"TEXT","name":"方案","required":true}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","fields":[{"key":"title","aiSuggestions":true},{"key":"priority","aiSuggestions":false}]},"stepGate":{"mode":"USER_CONFIRM","actionLabel":"确认方案"}},{"id":"end","type":"end"}],"edges":[{"id":"first","source":"start","target":"design"},{"id":"last","source":"design","target":"end"}]}`
	if _, err := conn.ExecContext(ctx, `INSERT INTO public.workflows (id,name,description,scope_type,scope_business_id,scene,status,owner_user_id,graph,call_count,created_at,updated_at)
VALUES ('77777777-7777-7777-7777-777777777777','需求设计','完整配置保留','ORGANIZATION','22222222-2222-2222-2222-222222222222','REQUIREMENT','PUBLISHED','11111111-1111-1111-1111-111111111111',$1::jsonb,9,'2026-10-01T01:02:03Z','2026-10-02T04:05:06Z')`, graph); err != nil {
		t.Fatal(err)
	}
	workflowCleanupExec(t, ctx, conn, `INSERT INTO public.workflow_publications (workflow_id,version,graph,created_by)
SELECT id,3,graph,owner_user_id FROM public.workflows;
INSERT INTO public.workflow_node_bindings (workflow_id,template_id,template_name,node_id,node_name,is_default)
VALUES ('77777777-7777-7777-7777-777777777777','55555555-5555-5555-5555-555555555555','需求流程','66666666-6666-6666-6666-666666666666','方案设计',true);
INSERT INTO public.workflow_favorites (workflow_id,user_id)
VALUES ('77777777-7777-7777-7777-777777777777','11111111-1111-1111-1111-111111111111');
CREATE TABLE public.workflow_execution_unrelated (id uuid PRIMARY KEY, payload jsonb);
INSERT INTO public.workflow_execution_unrelated VALUES (gen_random_uuid(),'{"keep":"同前缀也不删除"}');`)
	if bindings {
		workflowCleanupExec(t, ctx, conn, `CREATE TABLE public.agent_field_bindings (
id uuid PRIMARY KEY, agent_id uuid NOT NULL REFERENCES public.agents(id), entity_type varchar(32) NOT NULL,
field_key varchar(128) NOT NULL, output_path varchar(512) NOT NULL, sort_order integer NOT NULL DEFAULT 0,
created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(agent_id,entity_type,field_key));
INSERT INTO public.agent_field_bindings (id,agent_id,entity_type,field_key,output_path)
VALUES (gen_random_uuid(),'33333333-3333-3333-3333-333333333333','requirement','title','fields.title');`)
	}
	if proposals {
		workflowCleanupExec(t, ctx, conn, `CREATE TABLE public.field_proposals (
id uuid PRIMARY KEY, entity_type varchar(32) NOT NULL, entity_id uuid NOT NULL, field_key varchar(128) NOT NULL,
base_value_json jsonb NOT NULL, base_updated_at varchar(64) NOT NULL, proposed_value_json jsonb NOT NULL,
confirmed_value_json jsonb, reason text NOT NULL DEFAULT '', status varchar(16) NOT NULL,
source_agent_id uuid NOT NULL REFERENCES public.agents(id), source_run_id varchar(128) NOT NULL,
created_at timestamptz NOT NULL DEFAULT now(), resolved_at timestamptz, resolved_by uuid REFERENCES public.users(id),
UNIQUE(source_agent_id,source_run_id,entity_type,entity_id,field_key));
INSERT INTO public.field_proposals (id,entity_type,entity_id,field_key,base_value_json,base_updated_at,proposed_value_json,confirmed_value_json,status,source_agent_id,source_run_id,resolved_by)
VALUES (gen_random_uuid(),'requirement','44444444-4444-4444-4444-444444444444','title','"旧标题"','2026-10-01T01:02:03Z','"建议标题"','"已经确认的业务标题"','ACCEPTED','33333333-3333-3333-3333-333333333333','legacy-run','11111111-1111-1111-1111-111111111111');`)
	}
}

func workflowCleanupExec(t *testing.T, ctx context.Context, conn *sql.Conn, statement string) {
	t.Helper()
	if _, err := conn.ExecContext(ctx, statement); err != nil {
		t.Fatal(err)
	}
}

func workflowCleanupPreservedRows(t *testing.T, ctx context.Context, conn *sql.Conn) map[string]string {
	t.Helper()
	return workflowCleanupRows(t, ctx, conn, []string{
		"workflows", "workflow_publications", "workflow_node_bindings", "workflow_favorites",
		"users", "business", "agents", "requirements", "requirement_templates", "requirement_template_nodes",
		"workflow_execution_unrelated",
	})
}

func workflowCleanupRows(t *testing.T, ctx context.Context, conn *sql.Conn, tables []string) map[string]string {
	t.Helper()
	rows := make(map[string]string, len(tables))
	for _, table := range tables {
		// Table names are fixed test fixtures, never supplied by the DSN or user input.
		query := fmt.Sprintf(`SELECT COALESCE(jsonb_agg(to_jsonb(row) ORDER BY row.id), '[]'::jsonb)::text FROM public.%s row`, table)
		var snapshot string
		if err := conn.QueryRowContext(ctx, query).Scan(&snapshot); err != nil {
			t.Fatalf("snapshot %s: %v", table, err)
		}
		rows[table] = snapshot
	}
	return rows
}

func workflowCleanupAssertRows(t *testing.T, before, after map[string]string) {
	t.Helper()
	for table, expected := range before {
		if after[table] != expected {
			t.Errorf("cleanup changed preserved table %s: before=%s after=%s", table, expected, after[table])
		}
	}
}
