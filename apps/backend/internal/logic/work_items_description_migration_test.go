package logic

import (
	"os"
	"strings"
	"testing"
)

func TestWorkItemsDescriptionMigrationIsCanonicalAndSafeForExistingRows(t *testing.T) {
	required := []string{
		"begin;",
		"alter table public.work_items",
		"add column if not exists description text",
		"set description = ''",
		"where description is null",
		"alter column description set default ''",
		"alter column description set not null",
		"commit;",
	}

	var canonical []byte
	for _, path := range []string{
		"../../sql/migrations/add_work_items_description.sql",
		"../../../../scripts/sql/V024__work_items_description.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read work item description migration %s: %v", path, err)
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
	}
}
