/*
 * @file internal/queryengine/sources/feedback/fields.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner black-fe
 */
package feedback

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

const ListStateExpression = "CASE WHEN f.terminated_at IS NOT NULL THEN 'terminated' WHEN f.is_suspended THEN 'suspended' ELSE f.stage END"

const CurrentUserParticipantExpression = "EXISTS (SELECT 1 FROM feedback_participants fp_follow WHERE fp_follow.feedback_id = f.id AND fp_follow.deleted_at IS NULL AND fp_follow.user_id = ?)"

const BusinessNameExpression = "(SELECT b.name FROM business b WHERE b.id=f.business_id)"
const CurrentAssigneesScope = "FROM users u WHERE ((f.stage='pending_acceptance' AND u.id=f.created_by) OR (f.stage<>'pending_acceptance' AND EXISTS (SELECT 1 FROM feedback_participants p WHERE p.feedback_id=f.id AND p.user_id=u.id AND p.deleted_at IS NULL AND UPPER(p.role_code)=CASE WHEN f.stage='processing' THEN CASE WHEN f.feedback_type='suggestion' THEN 'PD' ELSE 'QC' END WHEN f.stage='pending_confirmation' THEN 'TS' WHEN f.stage='pending_review' THEN 'TSCHECK' ELSE '' END)))"
const CurrentAssigneesExpression = "(SELECT string_agg(DISTINCT u.username, '、' ORDER BY u.username) " + CurrentAssigneesScope + ")"

var FeedbackResource = queryengine.Resource{
	Entity: "feedback", Label: "用户反馈", Table: "feedback_tickets", Alias: "f",
	Fields: FeedbackFields,
}

var FeedbackFields = []*queryengine.Field{
	// Stable identifier membership is used by fixed query views; it is not a display column.
	{Key: "id", Label: "工作项ID", DataType: fieldtype.FieldText,
		Resolver:   queryengine.DirectColumnResolver{Expression: "f.id"},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: false, Operators: []operator.OperatorMeta{operator.OpInMeta}},
	},
	{
		Key: "mine_following", Label: "我跟进的", DataType: fieldtype.FieldMine,
		Resolver:   queryengine.DirectColumnResolver{Expression: CurrentUserParticipantExpression},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: []operator.OperatorMeta{operator.OpEqualsMeta}},
	},
	plainTextField("feedback_no", "编号", "f.feedback_no", "$.feedbackNo"),
	plainTextField("title", "名称", "f.title", "$.title"),
	businessNameField(),
	currentAssigneesField(),
	enumField("feedback_type", "单据类型", "f.feedback_type", "$.feedbackType"),
	enumField("stage", "当前阶段", "f.stage", "$.stage"),
	enumField("list_state", "状态", ListStateExpression, "$.listState"),
	{
		Key: "created_by", Label: "创建人", DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{Expression: "f.created_by"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true, Groupable: true, Columnable: true,
			Operators: []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpInMeta, operator.OpAllNotInMeta, operator.OpNotEqualsMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: "$.createdById", DictKey: "created_by",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser}},
	},
	timeField("created_at", "创建时间", "$.createdAt"),
	timeField("updated_at", "更新时间", "$.updatedAt"),
	timeField("closed_at", "关闭时间", "$.closedAt"),
}

func businessNameField() *queryengine.Field {
	field := textField("business_name", "业务线", BusinessNameExpression, "$.businessName")
	field.Capability.Groupable = true
	field.Capability.Operators = append(field.Capability.Operators, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta)
	// Keep saved name-based conditions valid while the shared filter builder
	// renders the same business selector used by other management lists.
	field.ValueProvider = &queryengine.ValueProvider{
		Endpoint: "/api/businesses?spaceId={spaceId}&includeInactiveChildren=true",
		OptionMapping: queryengine.SelectOptionMapping{
			ListPath: "$.data.list[*]", ValuePath: "name", DisplayNamePath: "name", HasChild: true,
			Children: &queryengine.SelectOptionMapping{
				ListPath: "children[*]", ValuePath: "name", DisplayNamePath: "name",
			},
		},
	}
	return field
}

func plainTextField(key, label, expression, jsonPath string) *queryengine.Field {
	field := textField(key, label, expression, jsonPath)
	field.Capability.Groupable = true
	field.Capability.Operators = []operator.OperatorMeta{operator.OpContainsMeta, operator.OpNotContainsMeta, operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}
	return field
}

func textField(key, label, expression, jsonPath string) *queryengine.Field {
	return &queryengine.Field{
		Key: key, Label: label, DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: expression},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Sortable: true, Columnable: true,
			Operators: []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpContainsMeta, operator.OpNotContainsMeta}},
		ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: jsonPath},
	}
}

func enumField(key, label, expression, jsonPath string) *queryengine.Field {
	return &queryengine.Field{
		Key: key, Label: label, DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: expression},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Sortable: true, Groupable: true, Columnable: true,
			Operators: []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpInMeta, operator.OpAllNotInMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}},
		ValueProvider: &queryengine.ValueProvider{Endpoint: "/api/query/options?entity=feedback&fieldKey=" + key,
			OptionMapping: queryengine.SelectOptionMapping{ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName"}},
		ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: jsonPath, DictKey: key,
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: key}},
	}
}

func timeField(key, label, jsonPath string) *queryengine.Field {
	return &queryengine.Field{
		Key: key, Label: label, DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "f." + key},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Sortable: true, Columnable: true, Groupable: true,
			Operators: operator.TemporalOperators()},
		ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: jsonPath},
	}
}

func currentAssigneesField() *queryengine.Field {
	f := textField("current_assignees", "当前处理人", CurrentAssigneesExpression, "$.currentAssignees")
	f.DataType = fieldtype.FieldUser
	f.Resolver = CurrentAssigneesResolver{}
	f.Capability.Operators = append(f.Capability.Operators, operator.OpInMeta, operator.OpAllNotInMeta)
	f.Capability.Operators = append(f.Capability.Operators, queryengine.CollectionOperators()...)
	f.Capability.Operators = append(f.Capability.Operators, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta)
	return f
}
