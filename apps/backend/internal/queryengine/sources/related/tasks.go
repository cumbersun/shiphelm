package related

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
)

// taskDefinition uses task-native values. The general WorkItemResource contains
// parent projections, so it is intentionally not reused for these predicates.
func taskDefinition(entity string) Definition {
	target := queryengine.Resource{Entity: "workflow_task", Table: "work_items", Alias: "wi", Fields: taskFields()}
	key, label, ownerID, taskType := "workflow_tasks", "需求流程任务", "wi.requirement_id", "requirement"
	owner := queryrequirement.RequirementResource
	joins := []queryengine.Join{{Type: "INNER", Table: "requirements", Alias: "r", On: "r.id::text = wi.requirement_id::text"}}
	if entity == "bug" {
		key, label, ownerID, taskType = "repair_tasks", "BUG 修复任务", "bwi.bug_id", "bug"
		owner = querybug.BugResource
		joins = []queryengine.Join{
			{Type: "INNER", Table: "bug_work_items", Alias: "bwi", On: "bwi.work_item_id::text = wi.id::text"},
			{Type: "INNER", Table: "bugs", Alias: "b", On: "b.id::text = bwi.bug_id::text"},
		}
	}
	target.DefaultFields = []*queryengine.Field{{Key: "task_scope", Resolver: queryengine.DirectColumnResolver{Expression: "wi.deleted_at IS NULL AND wi.work_item_type = '" + taskType + "'"}}}
	keys := []string{}
	for _, field := range target.Fields {
		keys = append(keys, field.Key)
	}
	definition := newDefinition(key, label, ownerID, target, keys)
	definition.OwnerScope, definition.Joins = &owner, joins
	return definition
}

func taskFields() []*queryengine.Field {
	selection := []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpInMeta, operator.OpAllNotInMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}
	fields := []*queryengine.Field{
		{Key: "title", Label: "任务名称", DataType: fieldtype.FieldText, Resolver: queryengine.DirectColumnResolver{Expression: "wi.title"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: []operator.OperatorMeta{operator.OpContainsMeta, operator.OpNotContainsMeta, operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}}},
		{Key: "status", Label: "任务状态", DataType: fieldtype.FieldEnum, Resolver: queryengine.DirectColumnResolver{Expression: "wi.status"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: selection}, ValueProvider: &queryengine.ValueProvider{Endpoint: "/api/query/options?entity=workflow_task&fieldKey=status", OptionMapping: queryengine.SelectOptionMapping{ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName"}}},
		{Key: "assignee_user", Label: "任务经办人", DataType: fieldtype.FieldUser, Resolver: queryengine.DirectColumnResolver{Expression: "wi.assignee_user_id"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: selection}},
		{Key: "created_by", Label: "任务创建人", DataType: fieldtype.FieldUser, Resolver: queryengine.DirectColumnResolver{Expression: "wi.created_by"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: selection}},
		{Key: "estimate_days", Label: "预估工期（天）", DataType: fieldtype.FieldOther, Resolver: queryengine.DirectColumnResolver{Expression: "wi.estimate_days"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpGtMeta, operator.OpGteMeta, operator.OpLtMeta, operator.OpLteMeta, operator.OpBetweenMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}}},
	}
	for _, date := range [][2]string{{"planned_start_at", "计划开始时间"}, {"planned_end_at", "计划结束时间"}, {"started_at", "实际开始时间"}, {"completed_at", "完成时间"}, {"created_at", "创建时间"}, {"updated_at", "更新时间"}} {
		fields = append(fields, &queryengine.Field{Key: date[0], Label: date[1], DataType: fieldtype.FieldTimestamptz, Resolver: queryengine.DirectColumnResolver{Expression: "wi." + date[0]}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: operator.TemporalOperators()}})
	}
	return fields
}
