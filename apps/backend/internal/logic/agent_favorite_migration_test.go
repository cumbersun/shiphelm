package logic

import (
	"os"
	"strings"
	"testing"
)

func TestAgentFavoriteMigrationDefinesRelationship(t *testing.T) {
	t.Parallel()
	required := []string{
		"create table if not exists public.agent_favorites",
		"agent_id uuid not null",
		"user_id uuid not null",
		"unique (user_id, agent_id)",
		"references public.agents(id)",
	}
	var canonical []byte
	for _, path := range []string{
		"../../sql/migrations/add_agent_favorites.sql",
		"../../../../scripts/sql/V031__agent_favorites.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read agent favorite migration %s: %v", path, err)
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
