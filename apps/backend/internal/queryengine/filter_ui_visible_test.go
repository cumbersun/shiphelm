package queryengine_test

import (
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	queryfeedback "gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	querymission "gateai_aicp/apps/backend/internal/queryengine/sources/mission"
	queryproject "gateai_aicp/apps/backend/internal/queryengine/sources/project"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	queryrequirementbug "gateai_aicp/apps/backend/internal/queryengine/sources/requirement_bug"
	queryschedule "gateai_aicp/apps/backend/internal/queryengine/sources/schedule"
	queryworkitem "gateai_aicp/apps/backend/internal/queryengine/sources/workitem"
)

func TestFilterableFieldsAreFilterUIVisible(t *testing.T) {
	catalogs := []struct {
		entity string
		fields []*queryengine.Field
	}{
		{entity: "requirement", fields: queryrequirement.RequirementFields},
		{entity: "requirement_bug", fields: queryrequirementbug.RequirementBugFields},
		{entity: "bug", fields: querybug.BugFields},
		{entity: "project", fields: queryproject.ProjectFields},
		{entity: "mission", fields: querymission.MissionFields},
		{entity: "workitem", fields: queryworkitem.WorkItemFields},
		{entity: "feedback", fields: queryfeedback.FeedbackFields},
		{entity: "schedule", fields: queryschedule.ScheduleFields},
	}

	for _, catalog := range catalogs {
		for _, field := range catalog.fields {
			if field == nil {
				continue
			}
			payload, err := json.Marshal(field.Capability)
			if err != nil {
				t.Fatalf("%s.%s marshal capability: %v", catalog.entity, field.Key, err)
			}
			encoded := string(payload)
			if strings.Contains(encoded, "searchable") {
				t.Errorf("%s.%s schema still contains searchable: %s", catalog.entity, field.Key, encoded)
			}
			if !strings.Contains(encoded, `"filterUIVisible":`) {
				t.Errorf("%s.%s schema missing filterUIVisible: %s", catalog.entity, field.Key, encoded)
			}
			// id stays filterable for internal membership queries and stays out of the filter dropdown.
			if field.Key == "id" {
				if field.Capability.FilterUIVisible {
					t.Errorf("%s.id FilterUIVisible must be false", catalog.entity)
				}
				continue
			}
			if field.Capability.Filterable && !field.Capability.FilterUIVisible {
				t.Errorf("%s.%s Filterable=true requires FilterUIVisible=true", catalog.entity, field.Key)
			}
		}
	}
}
