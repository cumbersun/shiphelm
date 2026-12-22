package related

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"strings"
)

func nodeDefinition() Definition {
	selection := []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpInMeta, operator.OpAllNotInMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}
	text := []operator.OperatorMeta{operator.OpContainsMeta, operator.OpNotContainsMeta, operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}
	users := append(append([]operator.OperatorMeta{}, selection...), queryengine.CollectionOperators()...)
	fields := []*queryengine.Field{
		{Key: "title", Label: "节点名称", DataType: fieldtype.FieldText, Resolver: queryengine.DirectColumnResolver{Expression: "rn.title"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: text}},
		{Key: "node_code", Label: "节点编码", DataType: fieldtype.FieldText, Resolver: queryengine.DirectColumnResolver{Expression: "rn.node_code"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: text}},
		{Key: "status", Label: "节点状态", DataType: fieldtype.FieldEnum, Resolver: queryengine.DirectColumnResolver{Expression: "rn.status"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: selection}, ValueProvider: &queryengine.ValueProvider{Endpoint: "/api/query/options?entity=requirement_node&fieldKey=status", OptionMapping: queryengine.SelectOptionMapping{ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName"}}},
		{Key: "assignee_user", Label: "节点负责人", DataType: fieldtype.FieldUser, Resolver: queryengine.DirectColumnResolver{Expression: "rn.assignee_user_id"}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: selection}},
		{Key: "schedule_users", Label: "排期负责人", DataType: fieldtype.FieldUser, Resolver: nodeScheduleUsersResolver{}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: users}},
	}
	// Match the displayed node schedule envelope. All undeleted task types count,
	// and dates may come from different tasks/people. Never fall back to rn dates.
	for _, date := range [][3]string{{"schedule_start_at", "排期开始时间", "MIN(wi.planned_start_at)"}, {"schedule_end_at", "排期结束时间", "MAX(wi.planned_end_at)"}} {
		expr := "(SELECT " + date[2] + " FROM work_items wi WHERE wi.requirement_node_id::text = rn.id::text AND wi.requirement_id::text = rn.requirement_id::text AND wi.deleted_at IS NULL)"
		fields = append(fields, &queryengine.Field{Key: date[0], Label: date[1], DataType: fieldtype.FieldTimestamptz, Resolver: queryengine.DirectColumnResolver{Expression: expr}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Operators: operator.TemporalOperators()}})
	}
	target := queryengine.Resource{Entity: "requirement_node", Table: "requirement_nodes", Alias: "rn", Fields: fields, DefaultFields: []*queryengine.Field{{Key: "node_not_deleted", Resolver: queryengine.DirectColumnResolver{Expression: "rn.deleted_at IS NULL"}}}}
	keys := []string{}
	for _, field := range fields {
		keys = append(keys, field.Key)
	}
	definition := newDefinition("related_nodes", "需求节点", "rn.requirement_id", target, keys)
	owner := queryrequirement.RequirementResource
	definition.OwnerScope = &owner
	definition.Joins = []queryengine.Join{{Type: "INNER", Table: "requirements", Alias: "r", On: "r.id::text = rn.requirement_id::text"}}
	return definition
}

type nodeScheduleUsersResolver struct{}

func nodeScheduleUsersSource(alias string) string {
	// Users that cannot be resolved (including deleted users) are not displayed.
	// Tasks without dates still contribute owners, just as the schedule response.
	return fmt.Sprintf("SELECT DISTINCT u.id::text AS value FROM work_items ns_wi INNER JOIN users u ON u.id::text = NULLIF(btrim(ns_wi.assignee_user_id::text), '') AND u.deleted_at IS NULL WHERE ns_wi.requirement_node_id::text = %s.id::text AND ns_wi.requirement_id::text = %s.requirement_id::text AND ns_wi.deleted_at IS NULL", alias, alias)
}

func (r nodeScheduleUsersResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	return &queryengine.ResolvedField{Expression: "(SELECT MIN(ns_values.value) FROM (" + nodeScheduleUsersSource(ctx.ResourceAlias) + ") ns_values)"}, nil
}

func (r nodeScheduleUsersResolver) BuildFilterSQL(ctx queryengine.ResolveContext, op operator.OperatorType, value any) (string, []any, error) {
	normalized, err := queryengine.NormalizeSelectionFilterValue(fieldtype.FieldUser, op, value)
	if err != nil {
		return "", nil, err
	}
	source := nodeScheduleUsersSource(ctx.ResourceAlias)
	if operator.IsCollectionOperator(op) {
		return queryengine.BuildCollectionFilterSQL(source, op, normalized)
	}
	exists := "EXISTS (SELECT 1 FROM (" + source + ") ns_values"
	switch op {
	case operator.OpIsEmpty:
		return "NOT " + exists + ")", nil, nil
	case operator.OpIsNotEmpty:
		return exists + ")", nil, nil
	case operator.OpEquals, operator.OpNotEquals, operator.OpIn, operator.OpAllNotIn:
		var values []any
		if scalar, ok := normalized.(string); ok {
			values = []any{scalar}
		} else {
			values = normalized.([]any)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(values)), ",")
		sql := exists + " WHERE ns_values.value IN (" + placeholders + "))"
		if op == operator.OpNotEquals || op == operator.OpAllNotIn {
			sql = "NOT " + sql
		}
		return sql, values, nil
	default:
		return "", nil, fmt.Errorf("unsupported node owner operator %s", op)
	}
}
