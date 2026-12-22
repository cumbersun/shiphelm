package logic

import (
	"os"
	"strings"
	"testing"
)

func TestQueryPlatformSchemaCompatibilityMigration(t *testing.T) {
	t.Parallel()

	required := []string{
		"alter table public.requirements",
		"add column if not exists iteration_id uuid null",
		"create index if not exists idx_requirements_iteration_id",
		"add column if not exists summary varchar(300)",
		"alter column summary type varchar(300)",
		"alter column summary set default ''",
		"alter column summary set not null",
		"add column if not exists lead_business_id uuid references public.business (id)",
		"create index if not exists idx_requirements_lead_business_id",
		"add column if not exists released_at timestamptz null",
		"create index if not exists idx_requirements_released_at",
		"alter table public.bugs",
		"create index if not exists idx_bugs_iteration_id",
		"create table if not exists public.user_view_pins",
		"view_id uuid not null references public.query_views (id) on delete cascade",
		"unique (user_id, view_id)",
		"create index if not exists idx_user_view_pins_user_id",
		"create index if not exists idx_user_view_pins_view_id",
	}

	paths := []string{
		"../../../../scripts/sql/V023__query_platform_schema_compatibility.sql",
		"../../sql/migrations/fix_query_platform_schema_compatibility.sql",
	}

	var canonical []byte
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read query platform schema migration %s: %v", path, err)
		}
		if canonical == nil {
			canonical = raw
		} else if string(canonical) != string(raw) {
			t.Errorf("migration %s differs from canonical script", path)
		}

		sqlText := strings.Join(strings.Fields(strings.ToLower(string(raw))), " ")
		for _, fragment := range required {
			if !strings.Contains(sqlText, fragment) {
				t.Errorf("migration %s missing %q", path, fragment)
			}
		}
	}
}
