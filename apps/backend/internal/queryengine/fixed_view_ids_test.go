/*
 * @file internal/queryengine/fixed_view_ids_test.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package queryengine_test

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	"gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	"gateai_aicp/apps/backend/internal/queryengine/sources/mission"
	"gateai_aicp/apps/backend/internal/queryengine/sources/project"
	"gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"testing"
)

func TestFixedViewIDMembershipContract(t *testing.T) {
	for _, r := range []queryengine.Resource{requirement.RequirementResource, project.ProjectResource, bug.BugResource, mission.MissionResource, feedback.FeedbackResource} {
		t.Run(r.Entity, func(t *testing.T) {
			for _, f := range r.Fields {
				if f.Key == "id" {
					if !f.Capability.Filterable {
						t.Fatal("id must be filterable")
					}
					return
				}
			}
			t.Fatal("fixed views require an id membership field")
		})
	}
}
