package logic

import (
	"os"
	"strings"
	"testing"
)

func TestActivityOutboxMigrationDefinesRequiredTableAndIndexes(t *testing.T) {
	t.Parallel()

	required := []string{
		"create table if not exists public.activity_outbox",
		"operation_id varchar(128) not null",
		"event_payload jsonb not null",
		"status varchar(32) not null default 'pending'",
		"retry_count int not null default 0",
		"next_retry_at timestamptz not null default now()",
		"create index if not exists idx_activity_outbox_status_retry",
		"create index if not exists idx_activity_outbox_operation",
	}
	var firstMigration []byte
	for _, path := range []string{
		"../../sql/migrations/add_activity_outbox.sql",
		"../../../../scripts/sql/V023__activity_outbox.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read activity outbox migration %s: %v", path, err)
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
	}
}
