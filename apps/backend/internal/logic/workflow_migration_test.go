package logic

import (
	"os"
	"strings"
	"testing"
)

func TestWorkflowMigrationStoresCompleteDraftGraph(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_workflows.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	sql := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
	for _, want := range []string{
		"create table if not exists public.workflows",
		"owner_user_id uuid not null",
		"graph jsonb not null",
		"call_count bigint not null default 0",
		"create table if not exists public.workflow_favorites",
		"create table if not exists public.workflow_publications",
		"create table if not exists public.workflow_node_bindings",
		"ux_workflow_node_bindings_default_target",
		"where is_default = true",
		"unique (workflow_id, version)",
		"unique (user_id, workflow_id)",
		"scope_type",
		"check (scope_type in ('personal', 'business_line', 'organization'))",
		"status",
		"idx_workflows_owner_updated",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("workflow migration missing %q", want)
		}
	}
}
