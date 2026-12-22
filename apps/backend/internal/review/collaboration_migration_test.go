package review

import (
	"os"
	"strings"
	"testing"
)

func TestCollaborationAssessmentMigrationIsIdempotentAndUnique(t *testing.T) {
	t.Parallel()

	required := []string{
		"create table if not exists public.collaboration_completion_events",
		"create table if not exists public.collaboration_notification_tasks",
		"create table if not exists public.collaboration_notification_attempts",
		"create table if not exists public.collaboration_assessment_notification_tasks",
		"unique(unit_id, cycle_id, round_id, recipient_user_id)",
		"create index if not exists idx_collaboration_assessment_notification_tasks_unit",
		"create index if not exists idx_collaboration_notification_tasks_dispatch",
		"create index if not exists idx_collaboration_assessment_jobs_dispatch",
		"for update skip locked",
	}

	var canonical []byte
	for _, path := range []string{
		"../../sql/migrations/add_collaboration_assessment.sql",
		"../../../../scripts/sql/V030__collaboration_assessment.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read collaboration migration %s: %v", path, err)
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
		if strings.Contains(sqlText, "create table public.") && !strings.Contains(sqlText, "create table if not exists") {
			t.Errorf("migration %s must use IF NOT EXISTS", path)
		}
		if strings.Contains(sqlText, "webhook_events") {
			t.Errorf("migration %s must not reuse webhook_events as delivery source", path)
		}
	}
}

func TestCollaborationWorkItemUniqueIndexIsTypeScoped(t *testing.T) {
	t.Parallel()
	required := []string{
		"drop index if exists public.uk_work_items_quality_review_source",
		"create unique index if not exists uk_work_items_quality_review_source",
		"extra #>> '{review,reviewtype}' = 'requirement_quality_review'",
		"create unique index if not exists uk_work_items_collaboration_assessment_source",
		"extra #>> '{review,reviewtype}' = 'requirement_collaboration_assessment'",
	}
	raw, err := os.ReadFile("../../sql/migrations/add_collaboration_assessment_work_item.sql")
	if err != nil {
		t.Fatalf("read work item unique index migration: %v", err)
	}
	copyRaw, err := os.ReadFile("../../../../scripts/sql/V031__collaboration_assessment_work_item.sql")
	if err != nil {
		t.Fatalf("read V031: %v", err)
	}
	if string(raw) != string(copyRaw) {
		t.Fatal("V031 must match apps/backend/sql/migrations/add_collaboration_assessment_work_item.sql")
	}
	sqlText := strings.ToLower(string(raw))
	for _, fragment := range required {
		if !strings.Contains(sqlText, fragment) {
			t.Errorf("work item unique index migration missing %q", fragment)
		}
	}
}
