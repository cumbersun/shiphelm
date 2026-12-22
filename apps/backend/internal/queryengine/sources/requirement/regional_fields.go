package requirement

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func regionalRequirementField(key, label, expression, path string, kind fieldtype.FieldType, ops []operator.OperatorMeta) *queryengine.Field {
	f := &queryengine.Field{
		Key: key, Label: label, DataType: kind,
		Resolver: queryengine.DirectColumnResolver{Expression: expression},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Columnable: true, Sortable: true,
			Groupable: kind == fieldtype.FieldEnum || key == "regional_collaboration_team", Operators: ops,
		},
		ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: path},
	}
	if kind == fieldtype.FieldEnum {
		f.ValueProvider = &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=" + key,
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName",
			},
		}
		f.ColumnDisplay.DictKey = key
		f.ColumnDisplay.Resolver = &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeIdentity}
		if key == "workflow_template" {
			f.ColumnDisplay.Resolver = &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: key}
		}
	}
	return f
}

var regionalOptionOperators = []operator.OperatorMeta{
	operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpInMeta, operator.OpAllNotInMeta,
	operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta,
}

var regionalRequirementFields = []*queryengine.Field{
	regionalRequirementField("workflow_template", "类型",
		"(SELECT rt_type.template_key FROM requirement_templates rt_type WHERE rt_type.id = r.template_id)",
		"$.templateName", fieldtype.FieldEnum, regionalOptionOperators),
	// The stored pointer is varchar in deployed databases; keep the indexed node ID as UUID.
	regionalRequirementField("current_node", "当前节点",
		"(SELECT current_node.title FROM requirement_nodes current_node WHERE current_node.id = NULLIF(r.current_visible_node_id::text, '')::uuid AND current_node.deleted_at IS NULL AND r.status <> 'DONE')",
		"$.currentNodeTitle", fieldtype.FieldEnum, regionalOptionOperators),
	regionalRequirementField("regional_publicity", "是否宣发", "(r.extra #>> '{lifecycle,regionalInfo,publicity}')", "$.regionalInfo.publicity",
		fieldtype.FieldEnum, regionalOptionOperators),
	regionalRequirementField("regional_operations", "运营需求", "(r.extra #>> '{lifecycle,regionalInfo,operations}')", "$.regionalInfo.operations",
		fieldtype.FieldEnum, regionalOptionOperators),
	regionalRequirementField("regional_source", "需求来源", "(r.extra #>> '{lifecycle,regionalInfo,source}')", "$.regionalInfo.source",
		fieldtype.FieldEnum, regionalOptionOperators),
	regionalRequirementField("regional_collaboration_team", "协作团队", "(r.extra #>> '{lifecycle,regionalInfo,collaborationTeam}')",
		"$.regionalInfo.collaborationTeam", fieldtype.FieldText, []operator.OperatorMeta{
			operator.OpContainsMeta, operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta,
		}),
	regionalRequirementField("regional_planned_completion_date", "计划完成时间",
		"NULLIF(r.extra #>> '{lifecycle,regionalInfo,plannedCompletionDate}', '')::date", "$.regionalInfo.plannedCompletionDate",
		fieldtype.FieldDate, operator.TemporalOperators()),
}
