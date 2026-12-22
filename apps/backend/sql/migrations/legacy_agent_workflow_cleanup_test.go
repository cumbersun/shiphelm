package migrations

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

const legacyAgentWorkflowCleanupMigration = "drop_legacy_agent_workflow_tables.sql"

var legacyAgentWorkflowTables = []string{
	"workflow_active_edges", "workflow_agent_messages", "workflow_attempts", "workflow_bind_tokens",
	"workflow_bindings", "workflow_checks", "workflow_definitions", "workflow_gateway_leases",
	"workflow_node_runs", "workflow_result_artifacts", "workflow_results", "workflow_run_events",
	"workflow_runs", "workflow_versions",
}

func TestDropLegacyAgentWorkflowTablesContract(t *testing.T) {
	raw, err := os.ReadFile(legacyAgentWorkflowCleanupMigration)
	if err != nil {
		t.Fatal(err)
	}
	withoutComments := regexp.MustCompile(`(?m)--[^\n]*`).ReplaceAllString(string(raw), "")
	var statements []string
	for _, statement := range strings.Split(withoutComments, ";") {
		if statement = strings.TrimSpace(statement); statement != "" {
			statements = append(statements, statement)
		}
	}
	if len(statements) != 3 || !strings.EqualFold(statements[0], "BEGIN") || !strings.EqualFold(statements[2], "COMMIT") {
		t.Fatalf("cleanup must contain one atomic DROP enclosed by BEGIN/COMMIT: %q", statements)
	}
	match := regexp.MustCompile(`(?is)^DROP\s+TABLE\s+IF\s+EXISTS\s+(.+)$`).FindStringSubmatch(statements[1])
	if match == nil {
		t.Fatalf("cleanup must use one DROP TABLE IF EXISTS: %q", statements[1])
	}
	allowed := make(map[string]bool, len(legacyAgentWorkflowTables))
	for _, table := range legacyAgentWorkflowTables {
		allowed["public."+table] = false
	}
	for _, name := range strings.Split(match[1], ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		seen, exists := allowed[name]
		if !exists || seen {
			t.Fatalf("cleanup must list each exact legacy public table once with default RESTRICT: %q", name)
		}
		allowed[name] = true
	}
	for table, found := range allowed {
		if !found {
			t.Errorf("missing legacy table cleanup: %s", table)
		}
	}
}
