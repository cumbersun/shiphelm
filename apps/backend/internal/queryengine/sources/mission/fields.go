/*
 * @file internal/queryengine/sources/mission/fields.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner totoro-wbe
 */
package mission

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

var MissionResource = queryengine.Resource{
	Entity:        "mission",
	Label:         "临时任务",
	Table:         "missions",
	Alias:         "m",
	Fields:        MissionFields,
	DefaultFields: DefaultFields,
}

var DefaultFields = []*queryengine.Field{
	{
		Key:      "mission_not_deleted",
		Label:    "临时任务软删过滤",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "m.deleted_at IS NULL",
		},
	},
	{
		Key:      "space_id",
		Label:    "空间隔离默认条件",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "m.space_id = ?",
		},
	},
	// 业务线权限：业务线范围 OR 我创建/我参与（见 buildAuthBusinessScopeFilter）。
	// 实际 SQL 由 query/search 注入。
	{
		Key:      "auth_business_ids",
		Label:    "业务线权限默认条件",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "auth_business_ids",
		},
	},
}

var MissionFields = []*queryengine.Field{
	{Key: "completed_at", Label: "完成时间", DataType: fieldtype.FieldTimestamptz,
		Resolver:   queryengine.DirectColumnResolver{Expression: "m.completed_at"},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Groupable: true, Sortable: true, Operators: operator.TemporalOperators()}},
	acceptanceEnumField("task_type", "任务类型", "COALESCE(m.task_type,'normal')", "$.taskType"),
	acceptanceEnumField("acceptance_result", "验收结果", "CASE WHEN m.task_type='acceptance' THEN COALESCE((SELECT ar.result FROM mission_acceptance_records ar WHERE ar.mission_id=m.id),'unselected') END", "$.acceptanceResult"),
	// Stable identifier membership is used by fixed query views; it is not a display column.
	{Key: "id", Label: "工作项ID", DataType: fieldtype.FieldText,
		Resolver:   queryengine.DirectColumnResolver{Expression: "m.id"},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: false, Operators: []operator.OperatorMeta{operator.OpInMeta}},
	},
	{
		Key:      "title",
		Label:    "任务名称",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.WorkItemTitleResolver{DefaultAlias: "m", NumberColumn: "mission_no", NumberPrefix: "MIS-", NumberWidth: 4},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpNotContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.title",
		},
	},
	{
		Key:      "status",
		Label:    "状态",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "m.status"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=mission&fieldKey=status",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.items[*]",
				ValuePath:       "value",
				DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.status",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeStatus},
			DictKey:  "status",
		},
	},
	{
		Key:      "priority",
		Label:    "优先级",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "m.priority"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=mission&fieldKey=priority",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.items[*]",
				ValuePath:       "value",
				DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.priority",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypePriority},
			DictKey:  "priority",
		},
	},
	{
		Key:      "lead_business",
		Label:    "主导业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{
				Expression: `(SELECT mb.business_id::text
					FROM mission_business mb
					WHERE mb.mission_id = m.id
						AND mb.deleted_at IS NULL
						AND mb.business_type = 'LEAD'
					ORDER BY mb.created_at ASC
					LIMIT 1)`,
			},
			LeafAlias:   "m_lead_business_leaf",
			ParentAlias: "m_lead_business_parent",
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/businesses-tree?spaceId={spaceId}",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.data.list[*]",
				ValuePath:       "id",
				DisplayNamePath: "name",
				HasChild:        true,
				NonSelectable:   true,
				Children: &queryengine.SelectOptionMapping{
					ListPath:        "businesses[*]",
					ValuePath:       "id",
					DisplayNamePath: "name",
					HasChild:        true,
					Children: &queryengine.SelectOptionMapping{
						ListPath:        "children[*]",
						ValuePath:       "id",
						DisplayNamePath: "name",
						HasChild:        false,
					},
				},
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.businesses[businessType=LEAD].businessId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeBusinessLine},
			DictKey:  "lead_business",
		},
	},
	{
		Key:      "iteration",
		Label:    "所属迭代",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.IterationColumnResolver{Expression: "m.iteration_id"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/iterations",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.data.list[*]",
				ValuePath:       "id",
				DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable:              true,
			NullInclusiveInequality: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.iterationId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeIteration},
			DictKey:  "iteration",
		},
	},
	{
		Key:      "assignee_user",
		Label:    "经办人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT mm.user_id::text
				FROM mission_members mm
				WHERE mm.mission_id = m.id
					AND mm.deleted_at IS NULL
					AND mm.member_type = 'OWNER'
				ORDER BY mm.created_at ASC
				LIMIT 1)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable:              true,
			NullInclusiveInequality: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.members[memberType=OWNER].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "assignee_user",
		},
	},
	{
		Key:      "estimate_days",
		Label:    "预估工时（人天）",
		DataType: fieldtype.FieldType("number"),
		Resolver: queryengine.DirectColumnResolver{Expression: "m.estimate_days"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpGtMeta,
				operator.OpGteMeta,
				operator.OpLtMeta,
				operator.OpLteMeta,
				operator.OpBetweenMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.estimateDays",
		},
	},
	{
		Key:      "planned_start_at",
		Label:    "开始排期",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "m.planned_start_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.plannedStartAt",
		},
	},
	{
		Key:      "planned_end_at",
		Label:    "结束排期",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "m.planned_end_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.plannedEndAt",
		},
	},
	{
		Key:      "created_by",
		Label:    "创建人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{Expression: "m.created_by"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
				operator.OpNotEqualsMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.createdBy",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "created_by",
		},
	},
	{
		Key:      "created_at",
		Label:    "创建时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "m.created_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.createdAt",
		},
	},
	{
		Key:      "updated_at",
		Label:    "更新时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "m.updated_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.updatedAt",
		},
	},
	{
		Key:      "mine_created",
		Label:    "我创建的",
		DataType: fieldtype.FieldMine,
		Resolver: queryengine.DirectColumnResolver{Expression: "m.created_by"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
			},
		},
	},
	{
		Key:      "mine_participated",
		Label:    "我参与的",
		DataType: fieldtype.FieldMine,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `EXISTS (
				SELECT 1
				FROM mission_members mm
				WHERE mm.mission_id = m.id
					AND mm.deleted_at IS NULL
					AND mm.member_type IN ('OWNER', 'PARTICIPANT')
					AND mm.user_id = ?
			)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
			},
		},
	},
	{
		Key:      "mine_watching",
		Label:    "我关注的",
		DataType: fieldtype.FieldMine,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `EXISTS (
				SELECT 1
				FROM mission_members mm
				WHERE mm.mission_id = m.id
					AND mm.deleted_at IS NULL
					AND mm.member_type = 'WATCHER'
					AND mm.user_id = ?
			)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
			},
		},
	},
}

// Both expressions start from the visible Mission. Candidate/selection rows are
// deliberately absent from filtering, grouping, counts and column projection.
func acceptanceEnumField(key, label, expression, path string) *queryengine.Field {
	return &queryengine.Field{Key: key, Label: label, DataType: fieldtype.FieldEnum, Resolver: queryengine.DirectColumnResolver{Expression: expression},
		ValueProvider: &queryengine.ValueProvider{Endpoint: "/api/query/options?entity=mission&fieldKey=" + key, OptionMapping: queryengine.SelectOptionMapping{ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName"}},
		Capability:    queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Sortable: true, Groupable: true, Columnable: true, Operators: []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpInMeta, operator.OpAllNotInMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}},
		ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: path, Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum}, DictKey: key}}
}
