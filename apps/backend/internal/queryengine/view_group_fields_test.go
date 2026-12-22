package queryengine_test

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	bug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	feedback "gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	mission "gateai_aicp/apps/backend/internal/queryengine/sources/mission"
	project "gateai_aicp/apps/backend/internal/queryengine/sources/project"
	requirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"testing"
)

func TestViewScalarFieldsCanGroup(t *testing.T) {
	cases := []struct {
		resource queryengine.Resource
		keys     []string
	}{
		{requirement.RequirementResource, []string{"requirement_no", "requires_translation", "expected_release_at", "initiator_business", "user", "watcher", "collaborator_business", "involved_roles", "title", "status", "actual_proposer", "created_at", "updated_at", "released_at", "completed_at", "proposed_at"}},
		{project.ProjectResource, []string{"created_by", "initiator_business", "collaborator_business", "name", "requirement_count", "project_cycle_days", "created_at", "updated_at"}},
		{bug.BugResource, []string{"bug_no", "title", "created_at", "updated_at", "resolved_at", "closed_at"}},
		{mission.MissionResource, []string{"title", "estimate_days", "planned_start_at", "planned_end_at", "completed_at", "created_at", "updated_at"}},
		{feedback.FeedbackResource, []string{"feedback_no", "title", "business_name", "created_at", "updated_at", "closed_at"}},
	}
	for _, tc := range cases {
		for _, key := range tc.keys {
			t.Run(tc.resource.Entity+"/"+key, func(t *testing.T) {
				for _, f := range tc.resource.Fields {
					if f.Key != key {
						continue
					}
					if !f.Capability.Filterable || !f.Capability.FilterUIVisible {
						t.Errorf("%s must support visible filters", key)
					}
					if !f.Capability.Groupable {
						t.Fatalf("%s must be available for grouping", key)
					}
					if _, err := f.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: tc.resource.Alias}); err != nil {
						t.Fatal(err)
					}
					return
				}
				t.Fatalf("missing field %s", key)
			})
		}
	}
}

func TestViewUnstructuredFieldsRemainUngroupable(t *testing.T) {
	for _, resource := range []queryengine.Resource{requirement.RequirementResource, project.ProjectResource, bug.BugResource, mission.MissionResource, feedback.FeedbackResource} {
		for _, field := range resource.Fields {
			switch field.Key {
			case "description", "summary", "note", "node_schedules", "background", "scope", "business_goal", "benefit_achievement", "positioning", "mine_created", "mine_participated", "mine_watching", "mine_following", "id":
				if field.Capability.Groupable {
					t.Errorf("%s.%s should not group", resource.Entity, field.Key)
				}
			}
		}
	}
}
