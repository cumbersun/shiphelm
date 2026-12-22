package handler

import (
	"encoding/json"
	"testing"

	queryreq "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
)

func TestRequirementSchemaCreatedAtColumn(t *testing.T) {
	// Exercise the serialized schema consumed by the list's column configuration.
	encoded, err := json.Marshal(buildQuerySchemaResponse(queryreq.RequirementResource))
	if err != nil {
		t.Fatal(err)
	}
	var response querySchemaResponse
	if err := json.Unmarshal(encoded, &response); err != nil {
		t.Fatal(err)
	}
	for _, group := range response.FieldGroups {
		for _, field := range group.Fields {
			if field.Key != "created_at" {
				continue
			}
			if field.Label != "创建时间" || !field.Capability.Columnable || !field.Capability.Sortable || !field.Capability.Filterable {
				t.Fatalf("created_at must support display, sort and filter: %+v", field)
			}
			if field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != "$.createdAt" {
				t.Fatalf("created_at display mapping = %+v", field.ColumnDisplay)
			}
			return
		}
	}
	t.Fatal("created_at missing from requirement schema")
}

func TestRequirementSchemaNumberColumn(t *testing.T) {
	encoded, err := json.Marshal(buildQuerySchemaResponse(queryreq.RequirementResource))
	if err != nil {
		t.Fatal(err)
	}
	var response querySchemaResponse
	if err := json.Unmarshal(encoded, &response); err != nil {
		t.Fatal(err)
	}
	for _, group := range response.FieldGroups {
		for _, field := range group.Fields {
			if field.Key != "requirement_no" {
				continue
			}
			if field.Label != "需求编号" || !field.Capability.Columnable {
				t.Fatalf("number must be an available display column: %+v", field)
			}
			if field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != "$.requirementNo" {
				t.Fatalf("number must use the existing public identifier: %+v", field.ColumnDisplay)
			}
			return
		}
	}
	t.Fatal("requirement_no missing from requirement schema")
}
