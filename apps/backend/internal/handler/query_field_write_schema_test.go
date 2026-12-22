package handler

import (
	"testing"

	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	queryworkitem "gateai_aicp/apps/backend/internal/queryengine/sources/workitem"
)

func TestQuerySchemaAdvertisesOnlyAuditedWritersWithoutMutatingRegistry(t *testing.T) {
	response := buildQuerySchemaResponse(queryrequirement.RequirementResource)
	found := false
	for _, group := range response.FieldGroups {
		for _, field := range group.Fields {
			if field.Key == "title" {
				found = true
				if field.WriteCapability == nil || !field.WriteCapability.Writable || field.WriteCapability.UpdateKey != "title" || field.WriteCapability.UpdateMode != "patch" {
					t.Fatalf("missing write contract: %+v", field)
				}
			}
			if field.Key == "status" && field.WriteCapability != nil {
				t.Fatal("status became an ordinary writer")
			}
		}
	}
	if !found {
		t.Fatal("missing title")
	}
	for _, field := range queryrequirement.RequirementResource.Fields {
		if field.WriteCapability != nil {
			t.Fatal("schema enrichment mutated shared registry")
		}
	}
	response = buildQuerySchemaResponse(queryworkitem.WorkItemResource)
	found = false
	for _, group := range response.FieldGroups {
		for _, field := range group.Fields {
			if field.Key == "planned_end_at" && field.WriteCapability != nil {
				t.Fatal("derived requirement date became writable")
			}
			if field.Key == "work_item_planned_end_at" {
				found = true
				if field.WriteCapability == nil || field.WriteCapability.UpdateKey != "planned_end_at" {
					t.Fatal("real work item schedule missing")
				}
			}
		}
	}
	if !found {
		t.Fatal("real work item date missing")
	}
}
