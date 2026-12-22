package logic

import (
	"os"
	"strings"
	"testing"
)

func TestAgentCatalogMigrationDefinesListMetadata(t *testing.T) {
	t.Parallel()

	required := []string{
		"add column if not exists scene",
		"add column if not exists version",
		"add column if not exists call_count",
		"add column if not exists favorite_count",
		"default '其他'",
		"default '0.0.1'",
		"default 0",
	}
	var canonical []byte
	for _, path := range []string{
		"../../sql/migrations/add_agent_catalog_metadata.sql",
		"../../../../scripts/sql/V030__agent_catalog_metadata.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read agent catalog migration %s: %v", path, err)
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
