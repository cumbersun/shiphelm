package migrations

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

const workflowExecutionCleanupMigration = "drop_workflow_execution_tables.sql"

func TestDropWorkflowExecutionTablesContract(t *testing.T) {
	raw, err := os.ReadFile(workflowExecutionCleanupMigration)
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
	if len(statements) != 4 || !strings.EqualFold(statements[0], "BEGIN") || !strings.EqualFold(statements[3], "COMMIT") {
		t.Fatalf("cleanup must contain only two drops enclosed by BEGIN/COMMIT: %q", statements)
	}
	allowed := map[string]bool{"field_proposals": false, "agent_field_bindings": false}
	drop := regexp.MustCompile(`(?i)^DROP\s+TABLE\s+IF\s+EXISTS\s+public\.(field_proposals|agent_field_bindings)$`)
	for _, statement := range statements[1:3] {
		match := drop.FindStringSubmatch(statement)
		if match == nil {
			t.Fatalf("cleanup must use an exact public legacy table name, IF EXISTS and default RESTRICT: %q", statement)
		}
		table := strings.ToLower(match[1])
		if allowed[table] {
			t.Fatalf("duplicate table cleanup: %s", table)
		}
		allowed[table] = true
	}
	for table, found := range allowed {
		if !found {
			t.Errorf("missing legacy table cleanup: %s", table)
		}
	}
}
