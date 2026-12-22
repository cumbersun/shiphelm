package requirement_bug

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
)

func TestRequirementBugResourceIdentity(t *testing.T) {
	if RequirementBugResource.Entity != "requirement_bug" {
		t.Fatalf("entity=%q, want requirement_bug", RequirementBugResource.Entity)
	}
	if strings.TrimSpace(RequirementBugResource.Label) == "" {
		t.Fatal("resource label must be defined for NLP/schema recognition")
	}
	if RequirementBugResource.Table != "bugs" {
		t.Fatalf("table=%q, want bugs", RequirementBugResource.Table)
	}
	if RequirementBugResource.Alias != "b" {
		t.Fatalf("alias=%q, want b", RequirementBugResource.Alias)
	}
}

func TestRequirementBugDefaultFieldsScopeToRequirement(t *testing.T) {
	var (
		hasSoftDelete     bool
		requirementFilter *queryengine.Field
	)
	for _, field := range DefaultFields {
		if field == nil {
			continue
		}
		if field.Key == "space_id" {
			t.Fatal("requirement_bug must not use space_id as a default condition")
		}
		if field.Key == "auth_business_ids" {
			t.Fatal("requirement_bug must not inherit space-level business auth default condition")
		}
		if field.Key == "bug_not_deleted" {
			hasSoftDelete = true
		}
		if field.Key == "requirement_id" {
			requirementFilter = field
		}
	}
	if !hasSoftDelete {
		t.Fatal("missing bug_not_deleted default condition")
	}
	if requirementFilter == nil {
		t.Fatal("missing requirement_id default condition")
	}
	if requirementFilter.DataType != fieldtype.FieldOther {
		t.Fatalf("requirement_id dataType=%s, want other", requirementFilter.DataType)
	}

	resolved, err := requirementFilter.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve requirement_id: %v", err)
	}
	expr := strings.TrimSpace(resolved.Expression)
	if !strings.Contains(expr, "b.requirement_id") {
		t.Fatalf("requirement_id expression missing b.requirement_id: %s", expr)
	}
	if n := strings.Count(expr, "?"); n != 1 {
		t.Fatalf("requirement_id placeholder count=%d, want 1", n)
	}
}

func TestRequirementBugFieldsCoverRequestedSchema(t *testing.T) {
	want := map[string]struct {
		label    string
		dataType fieldtype.FieldType
	}{
		"bug_no":         {label: "缺陷编号", dataType: fieldtype.FieldText},
		"bug_seq":        {label: "缺陷编号", dataType: fieldtype.FieldOther},
		"title":          {label: "标题", dataType: fieldtype.FieldText},
		"status":         {label: "状态", dataType: fieldtype.FieldEnum},
		"severity":       {label: "等级", dataType: fieldtype.FieldEnum},
		"requirement_no": {label: "需求编号", dataType: fieldtype.FieldText},
		"assignee_user":  {label: "经办人", dataType: fieldtype.FieldUser},
		"created_by":     {label: "创建人", dataType: fieldtype.FieldUser},
		"mine_created":   {label: "我创建的", dataType: fieldtype.FieldMine},
		"mine_assigned":  {label: "我经办的", dataType: fieldtype.FieldMine},
		"created_at":     {label: "创建时间", dataType: fieldtype.FieldTimestamptz},
		"updated_at":     {label: "更新时间", dataType: fieldtype.FieldTimestamptz},
	}

	got := map[string]*queryengine.Field{}
	for _, field := range RequirementBugFields {
		if field == nil {
			continue
		}
		if _, dup := got[field.Key]; dup {
			t.Fatalf("duplicate field key %q", field.Key)
		}
		got[field.Key] = field
	}

	if len(got) != len(want) {
		t.Fatalf("field count=%d, want %d keys=%v", len(got), len(want), keysOf(got))
	}
	for key, spec := range want {
		field, ok := got[key]
		if !ok {
			t.Fatalf("missing field %q", key)
		}
		if field.Label != spec.label {
			t.Fatalf("field %s label=%q, want %q", key, field.Label, spec.label)
		}
		if field.DataType != spec.dataType {
			t.Fatalf("field %s dataType=%s, want %s", key, field.DataType, spec.dataType)
		}
		if key != "bug_seq" && !field.Capability.Filterable {
			t.Fatalf("field %s must be filterable", key)
		}
	}
}

func TestRequirementBugTimeFieldsSupportFilterAndSort(t *testing.T) {
	for _, key := range []string{"created_at", "updated_at"} {
		field := mustField(t, key)
		if !field.Capability.Filterable {
			t.Fatalf("field %s must be filterable", key)
		}
		if !field.Capability.Sortable {
			t.Fatalf("field %s must be sortable", key)
		}
		resolved, err := field.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
		if err != nil {
			t.Fatalf("Resolve %s: %v", key, err)
		}
		if resolved.Expression != "b."+key {
			t.Fatalf("%s expression=%q, want b.%s", key, resolved.Expression, key)
		}
	}
}

func TestRequirementBugAssigneeReusesBugResolver(t *testing.T) {
	field := mustField(t, "assignee_user")
	if _, ok := field.Resolver.(querybug.AssigneeUserResolver); !ok {
		t.Fatalf("assignee_user resolver type=%T, want bug.AssigneeUserResolver", field.Resolver)
	}
}

func TestRequirementBugRequirementNoResolvesRelatedRequirement(t *testing.T) {
	field := mustField(t, "requirement_no")
	resolved, err := field.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve requirement_no: %v", err)
	}
	expr := resolved.Expression
	if !strings.Contains(expr, "requirement_no") || !strings.Contains(expr, "requirements") {
		t.Fatalf("requirement_no must read requirements.requirement_no, got %s", expr)
	}
	if !strings.Contains(expr, "b.requirement_id") {
		t.Fatalf("requirement_no must join via b.requirement_id, got %s", expr)
	}
}

func mustField(t *testing.T, key string) *queryengine.Field {
	t.Helper()
	for _, field := range RequirementBugFields {
		if field != nil && field.Key == key {
			return field
		}
	}
	t.Fatalf("field %s not found", key)
	return nil
}

func keysOf(fields map[string]*queryengine.Field) []string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	return keys
}

func TestRequirementBugNumberSearch(t *testing.T) {
	field := mustField(t, "bug_no")
	if !field.Capability.Filterable || !field.Capability.FilterUIVisible {
		t.Fatal("bug_no must support search")
	}
	resolver, ok := field.Resolver.(querybug.BugNoResolver)
	if !ok {
		t.Fatal("reuse BugNoResolver")
	}
	sql, args, err := resolver.BuildFilterSQL(queryengine.ResolveContext{ResourceAlias: "b"}, operator.OpContains, "BUG-3438")
	if err != nil || !strings.Contains(sql, "b.bug_no ILIKE ?") || len(args) != 1 || args[0] != "%BUG-3438%" {
		t.Fatalf("sql=%s args=%v err=%v", sql, args, err)
	}
}
