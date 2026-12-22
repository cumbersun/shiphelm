package queryengine_test

import (
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	queryproject "gateai_aicp/apps/backend/internal/queryengine/sources/project"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
)

// groupable 字段必须声明 is_empty/is_not_empty，否则 /query/groups 的 null 组头无法下钻到 /query/search。
func TestGroupableFieldsExposeEmptyOperators(t *testing.T) {
	cases := []struct {
		entity string
		fields []*queryengine.Field
	}{
		{entity: "requirement", fields: queryrequirement.RequirementFields},
		{entity: "bug", fields: querybug.BugFields},
		{entity: "project", fields: queryproject.ProjectFields},
	}

	for _, tc := range cases {
		for _, field := range tc.fields {
			if field == nil || !field.Capability.Groupable {
				continue
			}
			hasEmpty := false
			hasNotEmpty := false
			for _, op := range field.Capability.Operators {
				switch op.Operator {
				case operator.OpIsEmpty:
					hasEmpty = true
				case operator.OpIsNotEmpty:
					hasNotEmpty = true
				}
			}
			if !hasEmpty || !hasNotEmpty {
				t.Errorf("%s.%s groupable=true but missing is_empty/is_not_empty (empty=%v not_empty=%v)",
					tc.entity, field.Key, hasEmpty, hasNotEmpty)
			}
		}
	}
}
