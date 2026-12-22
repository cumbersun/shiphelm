package migrations

import (
	"os"
	"strings"
	"testing"
)

const workflowFormReferenceMigration = "normalize_workflow_form_field_references.sql"

func TestWorkflowFormReferenceMigrationIsConfigurationOnly(t *testing.T) {
	t.Run("execution migration removed", func(t *testing.T) {
		if _, err := os.Stat("add_agent_field_proposals.sql"); !os.IsNotExist(err) {
			t.Fatal("the combined proposal-table migration must be removed")
		}
	})
	t.Run("configuration migration has no execution storage", func(t *testing.T) {
		raw, err := os.ReadFile(workflowFormReferenceMigration)
		if err != nil {
			t.Fatal(err)
		}
		sql := strings.ToLower(string(raw))
		for _, forbidden := range []string{"agent_field_bindings", "field_proposals", "create table", "drop table", "workflow_publications"} {
			if strings.Contains(sql, forbidden) {
				t.Errorf("configuration migration contains forbidden execution/schema change %q", forbidden)
			}
		}
	})
}
