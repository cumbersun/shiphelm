package repo

import (
	"os"
	"strings"
	"testing"
)

func TestTaskArtifactOptionalTaskMigrationMatchesNodeUploadContract(t *testing.T) {
	required := []string{
		"begin;",
		"alter table public.task_artifacts",
		"alter column task_id drop not null",
		"commit;",
	}

	var canonical []byte
	for _, path := range []string{
		"../../sql/migrations/allow_task_artifacts_without_task.sql",
		"../../../../scripts/sql/V026__allow_task_artifacts_without_task.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read task artifact migration %s: %v", path, err)
		}
		if canonical == nil {
			canonical = raw
		} else if string(canonical) != string(raw) {
			t.Errorf("migration %s differs from canonical script", path)
		}
		sqlText := strings.ToLower(string(raw))
		for _, fragment := range required {
			if !strings.Contains(sqlText, fragment) {
				t.Errorf("migration %s missing %q", path, fragment)
			}
		}
		if strings.Contains(sqlText, "drop constraint") {
			t.Errorf("migration %s must preserve the task foreign key", path)
		}
	}

	setupScript, err := os.ReadFile("../../../../scripts/setup-local-dev.sh")
	if err != nil {
		t.Fatalf("read local setup script: %v", err)
	}
	if !strings.Contains(string(setupScript), "V026__allow_task_artifacts_without_task.sql") {
		t.Fatal("local setup must apply the task artifact optional-task migration")
	}
}
