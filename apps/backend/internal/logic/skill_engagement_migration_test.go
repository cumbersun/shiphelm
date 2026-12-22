package logic

import (
	"os"
	"strings"
	"testing"
)

func TestSkillEngagementMigrationDefinesRequiredTablesAndIndexes(t *testing.T) {
	t.Parallel()

	required := []string{
		"create table if not exists public.skill_favorites",
		"unique (user_id, skill_id)",
		"create index if not exists idx_skill_favorites_user_created",
		"create index if not exists idx_skill_favorites_skill",
		"create table if not exists public.skill_usage_events",
		"unique (task_id, skill_id)",
		"create index if not exists idx_skill_usage_user_template_skill",
		"create index if not exists idx_skill_usage_user_runtime_skill",
		"create index if not exists idx_skill_usage_skill_created",
		"work_item_id         uuid references public.work_items (id)",
	}
	var firstMigration []byte
	for _, path := range []string{
		"../../sql/migrations/add_skill_favorites_and_usage_events.sql",
		"../../../../scripts/sql/V020__skill_favorites_and_usage_events.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read skill engagement migration %s: %v", path, err)
		}
		if firstMigration == nil {
			firstMigration = raw
		} else if string(firstMigration) != string(raw) {
			t.Errorf("migration %s differs from canonical script", path)
		}
		sqlText := strings.ToLower(string(raw))
		for _, fragment := range required {
			if !strings.Contains(sqlText, fragment) {
				t.Errorf("migration %s missing %q", path, fragment)
			}
		}
		if strings.Contains(sqlText, "work_item_id         varchar references public.work_items (id)") {
			t.Errorf("migration %s must use UUID for work_item_id", path)
		}
	}
}
