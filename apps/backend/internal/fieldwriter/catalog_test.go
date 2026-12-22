package fieldwriter

import (
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine/enums"
	requirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
)

func TestCatalogUsesLiveSchemaAndOptions(t *testing.T) {
	field := requirement.RequirementFields[0]
	for _, candidate := range requirement.RequirementFields {
		if candidate.Key == "title" {
			field = candidate
		}
	}
	old := field.Label
	field.Label = "改名后的需求名称"
	defer func() { field.Label = old }()
	title, ok := Lookup("requirement", "title")
	if !ok || title.Label != field.Label || title.UpdateKey != "title" {
		t.Fatalf("not live: %+v", title)
	}
	oldOptions := enums.StaticFieldOptions["requirement"]["priority"]
	enums.StaticFieldOptions["requirement"]["priority"] = []enums.EnumOption{{Value: "P4", DisplayName: "新选项"}}
	defer func() { enums.StaticFieldOptions["requirement"]["priority"] = oldOptions }()
	priority, _ := Lookup("requirement", "priority")
	if len(priority.Options) != 1 || priority.Options[0].Value != "P4" {
		t.Fatalf("stale options: %+v", priority)
	}
	if ValidateValue(priority, "P1") == nil || ValidateValue(priority, "P4") != nil {
		t.Fatal("enum validation does not use live catalog")
	}
}

func TestWriterRejectsReadOnlyAndInvalidValues(t *testing.T) {
	for _, key := range []string{"status", "current_visible_node", "space_id", "requirement_not_deleted", "project"} {
		if _, ok := Lookup("requirement", key); ok {
			t.Fatalf("unsafe writer %s", key)
		}
	}
	title, _ := Lookup("requirement", "title")
	for _, v := range []any{nil, 123, "  "} {
		if ValidateValue(title, v) == nil {
			t.Fatalf("accepted %v", v)
		}
	}
	date, _ := Lookup("requirement", "expected_release_at")
	if ValidateValue(date, "2026-02-30") == nil || ValidateValue(date, "2026-10-09") != nil {
		t.Fatal("invalid date validation")
	}
	number, _ := Lookup("work_item", "estimate_days")
	if ValidateValue(number, -1.0) == nil || ValidateValue(number, 2.0) != nil {
		t.Fatal("invalid estimate validation")
	}
}
