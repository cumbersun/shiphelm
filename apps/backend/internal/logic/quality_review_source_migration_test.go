package logic

import (
	"os"
	"strings"
	"testing"
)

func TestQualityReviewSourceMigrationDefinesOneToOneRelation(t *testing.T) {
	required := []string{
		"alter column id type uuid using id::text::uuid",
		"add column source_work_item_id uuid null",
		"alter column source_work_item_id type uuid",
		"attr.attname = 'work_item_id'",
		"alter column %i type uuid",
		"pg_get_constraintdef(fk.oid, true)",
		"foreign key (source_work_item_id)",
		"references public.work_items(id)",
		"drop index if exists public.uk_work_items_requirement_review_type",
		"create unique index if not exists uk_work_items_requirement_info_review",
		"create unique index if not exists uk_work_items_quality_review_source",
		"where work_item_type = 'review'",
		"and source_work_item_id is not null",
		"requirement_quality_review",
	}

	var canonical []byte
	for _, path := range []string{
		"../../sql/migrations/add_quality_review_source_work_item.sql",
		"../../../../scripts/sql/V028__quality_review_source_work_item.sql",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read quality review migration %s: %v", path, err)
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
		if strings.Contains(sqlText, "source_work_item_id varchar") {
			t.Errorf("migration %s must use UUID for source_work_item_id", path)
		}
	}
}

func TestQualityReviewProjectionHelpers(t *testing.T) {
	if got := qualityReviewTitle("  编写 PRD  "); got != "质量审查 · 编写 PRD" {
		t.Fatalf("quality review title = %q", got)
	}
	for _, test := range []struct {
		status string
		want   string
	}{
		{status: "pending", want: "pending"},
		{status: "in_progress", want: "pending"},
		{status: "completed", want: "in_progress"},
	} {
		if got := qualityReviewStatusForSource(test.status); got != test.want {
			t.Errorf("source status %q => %q, want %q", test.status, got, test.want)
		}
	}
}
