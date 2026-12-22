/**
 * @file internal/queryengine/sources/requirement/view_group_fields.go
 * @module query-views
 * @description 需求视图关联分组字段；BUG/项目复用生产 Schema，任务取需求下工作项。
 * @owner hankin
 */
package requirement

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	queryproject "gateai_aicp/apps/backend/internal/queryengine/sources/project"
)

// ViewGroupingResource leaves the production entities and their field lists unchanged.
func ViewGroupingResource() queryengine.Resource {
	resource := RequirementResource
	resource.Fields = append([]*queryengine.Field{}, resource.Fields...)
	taskFields := []*queryengine.Field{
		{Key: "status", Label: "状态", DataType: fieldtype.FieldEnum, Resolver: queryengine.DirectColumnResolver{Expression: "wi.status"}, Capability: queryengine.FieldCapability{Groupable: true}, ValueProvider: &queryengine.ValueProvider{Endpoint: "/api/query/options?entity=mission&fieldKey=status", OptionMapping: queryengine.SelectOptionMapping{ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName"}}, ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: "$.status", DictKey: "status", Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeStatus}}},
		{Key: "assignee_user", Label: "经办人", DataType: fieldtype.FieldUser, Resolver: queryengine.DirectColumnResolver{Expression: "wi.assignee_user_id::text"}, Capability: queryengine.FieldCapability{Groupable: true}, ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: "$.assigneeUserId", DictKey: "assignee_user", Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser}}},
	}
	for _, source := range []struct {
		entity string
		fields []*queryengine.Field
	}{{"task", taskFields}, {"bug", querybug.BugFields}, {"project", queryproject.ProjectFields}} {
		for _, field := range source.fields {
			if !field.Capability.Groupable {
				continue
			}
			copyField := *field
			copyField.Key = "view_" + source.entity + "__" + field.Key
			copyField.Resolver = queryengine.ViewGroupProjection{Entity: source.entity, Key: field.Key}
			copyField.Capability = queryengine.FieldCapability{Groupable: true, Operators: []operator.OperatorMeta{}}
			// Keep display metadata for resolving group values, without exposing a new table column.
			resource.Fields = append(resource.Fields, &copyField)
		}
	}
	return resource
}

func TaskGroupingResource() queryengine.Resource {
	fields := []*queryengine.Field{}
	for _, field := range ViewGroupingResource().Fields {
		if p, ok := field.Resolver.(queryengine.ViewGroupProjection); ok && p.Entity == "task" {
			copyField := *field
			copyField.Key = p.Key
			if p.Key == "status" {
				copyField.Resolver = queryengine.DirectColumnResolver{Expression: "wi.status"}
			} else {
				copyField.Resolver = queryengine.DirectColumnResolver{Expression: "wi.assignee_user_id::text"}
			}
			fields = append(fields, &copyField)
		}
	}
	return queryengine.Resource{Entity: "mission", Table: "work_items", Alias: "wi", Fields: fields}
}
