package taskprogress

import (
	"os"
	"strings"
	"testing"
)

func TestTaskProgressMigrationContainsMonotonicAndProjectionTables(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_task_progress_engine.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for _, required := range []string{"task_progress_current", "engine_generation", "task_progress_result_history", "task_progress_abee_outbox", "task_progress_feedback", "UNIQUE (origin_type, origin_ref_id)"} {
		if !strings.Contains(sql, required) {
			t.Fatalf("migration is missing %q", required)
		}
	}
}
