//go:build integration

package model

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/agentmcp"

	_ "github.com/lib/pq"
)

func TestAgentMCPSeedIsRerunnableAndRevivesSoftDeletes(t *testing.T) {
	dsn := os.Getenv("AGENT_MCP_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AGENT_MCP_TEST_POSTGRES_DSN is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	schema := fmt.Sprintf("agent_mcp_seed_%d", time.Now().UnixNano())
	quotedSchema := `"` + schema + `"`
	if _, err := db.ExecContext(ctx, `CREATE SCHEMA `+quotedSchema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS `+quotedSchema+` CASCADE`)
	})

	setup := fmt.Sprintf(`
CREATE TABLE %[1]s.permission_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_key varchar(64) NOT NULL UNIQUE,
    name varchar(128) NOT NULL,
    api_path varchar(256) NOT NULL,
    http_method varchar(8) NOT NULL,
    resource_type varchar(32) NOT NULL,
    operation_type varchar(16) NOT NULL,
    description text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    UNIQUE (api_path, http_method)
);
CREATE TABLE %[1]s.permission_group_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id uuid NOT NULL,
    permission_item_id uuid NOT NULL REFERENCES %[1]s.permission_items(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);
CREATE UNIQUE INDEX permission_group_items_active_key
ON %[1]s.permission_group_items (group_id, permission_item_id)
WHERE deleted_at IS NULL;
CREATE TABLE %[1]s.audit_rules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    method varchar(8) NOT NULL,
    path_pattern varchar(256) NOT NULL,
    enabled boolean NOT NULL,
    resource_type varchar(32) NOT NULL,
    action_type varchar(64) NOT NULL,
    description text,
    priority integer NOT NULL,
    field_extractors jsonb NOT NULL,
    display_fields jsonb NOT NULL,
    prev_state_config jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (method, path_pattern)
);
INSERT INTO %[1]s.permission_items
    (id, item_key, name, api_path, http_method, resource_type, operation_type)
VALUES
    ('10000000-0000-0000-0000-000000000001', 'REQUIREMENT_VIEW', 'view', '/base/requirement/view', 'GET', 'REQUIREMENT', 'READ'),
    ('10000000-0000-0000-0000-000000000002', 'REQUIREMENT_EDIT', 'edit', '/base/requirement/edit', 'PATCH', 'REQUIREMENT', 'UPDATE'),
    ('10000000-0000-0000-0000-000000000003', 'REQUIREMENT_CREATE', 'create', '/base/requirement/create', 'POST', 'REQUIREMENT', 'CREATE'),
    ('10000000-0000-0000-0000-000000000004', 'CARD_VIEW', 'card view', '/base/card/view', 'GET', 'CARD', 'READ'),
    ('10000000-0000-0000-0000-000000000005', 'CARD_EDIT', 'card edit', '/base/card/edit', 'PATCH', 'CARD', 'UPDATE'),
    ('10000000-0000-0000-0000-000000000006', 'CARD_CREATE', 'card create', '/base/card/create', 'POST', 'CARD', 'CREATE'),
    ('10000000-0000-0000-0000-000000000007', 'REQUIREMENT_LIST', 'list', '/base/requirement/list', 'GET', 'REQUIREMENT', 'READ'),
    ('10000000-0000-0000-0000-000000000008', 'PROJECT_LIST', 'project list', '/base/project/list', 'GET', 'PROJECT', 'READ'),
    ('10000000-0000-0000-0000-000000000009', 'AGENT_ACTION_PRECHECK', 'legacy precheck', '/api/agent/actions:precheck', 'POST', 'AGENT_ACTION', 'UPDATE'),
    ('10000000-0000-0000-0000-000000000010', 'AGENT_WORK_ITEM_ASSIGN_BATCH', 'legacy batch assignment', '/api/agent/work-items:assign-batch', 'POST', 'WORK_ITEM', 'UPDATE');
INSERT INTO %[1]s.permission_group_items (id, group_id, permission_item_id)
SELECT ('20000000-0000-0000-0000-' || lpad(row_number() OVER ()::text, 12, '0'))::uuid,
       '90000000-0000-0000-0000-000000000001'::uuid, id
FROM %[1]s.permission_items;
INSERT INTO %[1]s.audit_rules
    (method, path_pattern, enabled, resource_type, action_type, description, priority, field_extractors, display_fields, prev_state_config)
VALUES
    ('POST', '/api/agent/work-items:assign-batch', true, 'WORK_ITEM', 'AGENT_WORK_ITEM_ASSIGN_BATCH',
     'legacy batch assignment', 120, '[]'::jsonb, '[]'::jsonb, '{}'::jsonb);
`, quotedSchema)
	if _, err := db.ExecContext(ctx, setup); err != nil {
		t.Fatal(err)
	}

	seedPath := filepath.Join("..", "..", "sql", "seeds", "configure_agent_mcp_permissions_and_audit.sql")
	seedBytes, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	seed := strings.ReplaceAll(string(seedBytes), "public.", quotedSchema+".")
	for run := 1; run <= 2; run++ {
		if _, err := db.ExecContext(ctx, seed); err != nil {
			t.Fatalf("seed run %d failed: %v", run, err)
		}
	}

	softDelete := fmt.Sprintf(`
UPDATE %[1]s.permission_items SET deleted_at=now()
WHERE item_key IN ('AGENT_REQUIREMENT_CONTEXT', 'AGENT_REQUIREMENT_LIST');
UPDATE %[1]s.permission_group_items SET deleted_at=now()
WHERE permission_item_id IN (
    SELECT id FROM %[1]s.permission_items
    WHERE item_key IN ('AGENT_REQUIREMENT_UPDATE', 'AGENT_REQUIREMENT_LIST')
);
`, quotedSchema)
	if _, err := db.ExecContext(ctx, softDelete); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, seed); err != nil {
		t.Fatalf("seed after soft delete failed: %v", err)
	}

	activeAgentRouteCount := len(agentmcp.RoutePermissionMappings())
	const retiredAgentRouteCount = 2 // legacy rows inserted by this test fixture
	// The active rows must match the runtime route catalog (dynamic, avoids
	// hardcoded counts going stale as routes are added by concurrent work).
	// The fixture also retains two soft-deleted legacy rows to verify
	// migration history.
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_items WHERE item_key LIKE 'AGENT_%%'`, quotedSchema), activeAgentRouteCount+retiredAgentRouteCount)
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_items WHERE item_key LIKE 'AGENT_%%' AND deleted_at IS NULL`, quotedSchema), activeAgentRouteCount)
	// 2026-08-14 N1/N2: AGENT_BUG_COMMENT_CREATE and AGENT_BUG_ENUM_LIST retired
	// (泛化为 AGENT_COMMENT_LIST/AGENT_COMMENT_SAVE/AGENT_ENUM_LIST)。
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_items WHERE item_key = 'AGENT_ENUM_LIST' AND deleted_at IS NULL`, quotedSchema), 1)
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_items WHERE item_key = 'AGENT_COMMENT_SAVE' AND deleted_at IS NULL`, quotedSchema), 1)
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_items WHERE item_key = 'AGENT_COMMENT_LIST' AND deleted_at IS NULL`, quotedSchema), 1)
	// AGENT_BUG_ENUM_LIST/AGENT_BUG_COMMENT_CREATE 的退役 UPDATE 在这个测试的干净 schema 里是
	// 空操作（这两个 key 从未像 AGENT_ACTION_PRECHECK 那样被预置为"已存在的历史行"），
	// 该退役逻辑真正生效的场景是跑在已经跑过旧版 seed 文件的真实数据库上，不在本测试覆盖范围内。
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_items WHERE item_key = 'AGENT_REQUIREMENT_NODE_SEARCH' AND deleted_at IS NULL`, quotedSchema), 1)
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_items WHERE item_key = 'AGENT_ACTION_PRECHECK' AND deleted_at IS NOT NULL`, quotedSchema), 1)
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_items WHERE item_key = 'AGENT_WORK_ITEM_ASSIGN_BATCH' AND deleted_at IS NOT NULL`, quotedSchema), 1)
	// Match the complete seed audit catalog instead of a count that goes stale
	// whenever an existing API receives its required audit metadata.
	auditCount := len(regexp.MustCompile(`\('(?:GET|POST|PATCH|DELETE)', '[^']+', true, '[^']+', 'AGENT_[^']+'`).FindAllString(seed, -1))

	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.audit_rules WHERE action_type LIKE 'AGENT_%%' AND enabled = true`, quotedSchema), auditCount)
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.audit_rules WHERE action_type = 'AGENT_WORK_ITEM_ASSIGN_BATCH' AND enabled = false`, quotedSchema), 1)
	assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_group_items pgi JOIN %s.permission_items pi ON pi.id=pgi.permission_item_id WHERE pi.item_key LIKE 'AGENT_%%' AND pgi.deleted_at IS NULL`, quotedSchema, quotedSchema), 0)
	assertAgentRouteCatalogMatchesRuntime(t, db, quotedSchema)
	// Reproduce the test deployment's drift, then repair twice without a full seed.
	if _, err := db.Exec(`UPDATE ` + quotedSchema + `.permission_items SET api_path='/api/agent/artifact-uploads/*' WHERE item_key='AGENT_ARTIFACT_UPLOAD_COMPLETE'; DELETE FROM ` + quotedSchema + `.permission_items WHERE item_key='AGENT_IMAGE_UPLOAD'; DELETE FROM ` + quotedSchema + `.audit_rules WHERE action_type IN ('AGENT_PROJECT_GET','AGENT_LARK_CHAT_GET','AGENT_LARK_CHAT_SAVE');`); err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile(filepath.Join("..", "..", "sql", "migrations", "repair_agent_mcp_runtime_catalog.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for run := 0; run < 2; run++ {
		if _, err := db.Exec(strings.ReplaceAll(string(migration), "public.", quotedSchema+".")); err != nil {
			t.Fatal(err)
		}
		assertAgentRouteCatalogMatchesRuntime(t, db, quotedSchema)
		assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.audit_rules WHERE action_type IN ('AGENT_PROJECT_GET','AGENT_LARK_CHAT_GET','AGENT_LARK_CHAT_SAVE') AND enabled`, quotedSchema), 3)
		assertSeedCount(t, db, fmt.Sprintf(`SELECT count(*) FROM %s.permission_group_items pgi JOIN %s.permission_items pi ON pi.id=pgi.permission_item_id WHERE pi.item_key LIKE 'AGENT_%%' AND pgi.deleted_at IS NULL`, quotedSchema, quotedSchema), 0)
	}
	assertAgentPermissionItemsNeverReceiveIndependentGrants(t, db, quotedSchema, seed)
}

func assertAgentPermissionItemsNeverReceiveIndependentGrants(t *testing.T, db *sql.DB, quotedSchema, seed string) {
	t.Helper()

	const independentGroupID = "90000000-0000-0000-0000-000000000002"
	independentGrant := fmt.Sprintf(`
INSERT INTO %[1]s.permission_group_items (group_id, permission_item_id)
SELECT '%[2]s'::uuid, id
FROM %[1]s.permission_items
WHERE item_key = 'AGENT_REQUIREMENT_UPDATE';
`, quotedSchema, independentGroupID)
	if _, err := db.Exec(independentGrant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(seed); err != nil {
		t.Fatalf("seed after independent Agent grant failed: %v", err)
	}
	assertSeedCount(t, db, fmt.Sprintf(`
SELECT count(*)
FROM %s.permission_group_items
WHERE group_id = '%s'::uuid
  AND deleted_at IS NULL`, quotedSchema, independentGroupID), 0)
}

func assertSeedCount(t *testing.T, db *sql.DB, query string, want int) {
	t.Helper()
	var got int
	if err := db.QueryRow(query).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("query %q count=%d want=%d", query, got, want)
	}
}

func assertAgentRouteCatalogMatchesRuntime(t *testing.T, db *sql.DB, schema string) {
	t.Helper()
	for _, mapping := range agentmcp.RoutePermissionMappings() {
		var path, method string
		if err := db.QueryRow(`SELECT api_path, http_method FROM `+schema+`.permission_items WHERE item_key=$1 AND deleted_at IS NULL`, mapping.AgentKey).Scan(&path, &method); err != nil {
			t.Fatal(err)
		}
		if path != mapping.Path || method != mapping.Method {
			t.Errorf("%s catalog = %s %s, runtime = %s %s", mapping.AgentKey, method, path, mapping.Method, mapping.Path)
		}
	}
}
