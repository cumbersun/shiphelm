/*
 * @file internal/queryengine/sources/project/fields.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package project

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

var ProjectResource = queryengine.Resource{
	Entity:        "project",
	Label:         "项目",
	Table:         "projects",
	Alias:         "p",
	Fields:        ProjectFields,
	DefaultFields: DefaultFields,
}

var DefaultFields = []*queryengine.Field{
	// 主表固有软删条件：仅查询未删除项目。
	{
		Key:      "project_not_deleted",
		Label:    "项目软删过滤",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "p.deleted_at IS NULL",
		},
	},
	{
		Key:      "space_id",
		Label:    "空间隔离默认条件",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "p.space_id = ?",
		},
	},
	// 业务线权限：业务线范围 OR 我创建/我参与/我关注（见 buildAuthBusinessScopeFilter）。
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

// ProjectFields 列表字段顺序即为前端默认列展示顺序。
// 默认展示列（前9个）：项目名称、项目类型、健康度、项目等级、状态、主导业务线、需求数、立项时间。
var ProjectFields = []*queryengine.Field{
	// Stable identifier membership is used by fixed query views; it is not a display column.
	{Key: "id", Label: "工作项ID", DataType: fieldtype.FieldText,
		Resolver:   queryengine.DirectColumnResolver{Expression: "p.id"},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: false, Operators: []operator.OperatorMeta{operator.OpInMeta}},
	},
	// === 默认展示列（按前端顺序） ===
	{
		Key:      "name",
		Label:    "项目名称",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.name"},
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
			JsonPath: "$.name",
		},
	},
	{
		Key:      "project_type",
		Label:    "项目类型",
		DataType: fieldtype.FieldEnum,
		// 历史数据存在旧枚举值（BUSINESS/TECH/ITERATION），查询统一按标准值返回，避免筛选漏数。
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(CASE
				WHEN p.project_type IN ('BUSINESS', '业务立项项目') THEN 'construction'
				WHEN p.project_type IN ('TECH', '技术立项项目') THEN 'evolution'
				WHEN p.project_type IN ('ITERATION', '常规迭代需求') THEN 'iteration'
				WHEN p.project_type IN ('IMPROVEMENT', '改善型') THEN 'improvement'
				WHEN p.project_type IN ('GOVERNANCE', '治理型') THEN 'governance'
				ELSE p.project_type
			END)`,
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=project&fieldKey=project_type",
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
			JsonPath: "$.projectType",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "project_type"},
			DictKey:  "project_type",
		},
	},
	{
		Key:      "health_status",
		Label:    "健康度",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.health_status"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=project&fieldKey=health_status",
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
			JsonPath: "$.healthStatus",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "health_status"},
			DictKey:  "health_status",
		},
	},
	{
		Key:      "project_level",
		Label:    "项目等级",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.project_level"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=project&fieldKey=project_level",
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
			JsonPath: "$.projectLevel",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "project_level"},
			DictKey:  "project_level",
		},
	},
	{
		Key:      "status",
		Label:    "项目状态",
		DataType: fieldtype.FieldEnum,
		// 旧状态 → 新状态映射（与详情页保持一致），上线时 SQL 迁移已清洗存量数据，
		// 兼容期保留双值映射避免遗漏。
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(CASE
				WHEN p.status IN ('planning', 'TODO') THEN 'approved'
				WHEN p.status IN ('in_progress', 'DOING') THEN 'executing'
				WHEN p.status IN ('completed', 'DONE') THEN 'pending_closure'
				ELSE p.status
			END)`,
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=project&fieldKey=status",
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
		Key:      "lead_business",
		Label:    "主导业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{Expression: "p.lead_business_id"},
			LeafAlias:    "p_lead_business_leaf",
			ParentAlias:  "p_lead_business_parent",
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
			JsonPath: "$.leadBusinessId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeBusinessLine},
			DictKey:  "lead_business",
		},
	},
	{
		Key:      "requirement_count",
		Label:    "需求数",
		DataType: fieldtype.FieldOther,
		Resolver: RequirementCountResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: true,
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
			JsonPath: "$.requirementCount",
		},
	},
	{
		Key:      "approval_date",
		Label:    "立项时间",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.approval_date"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.approvalDate",
		},
	},
	// === 其他列 ===
	{
		Key:      "priority",
		Label:    "优先级",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.priority"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=project&fieldKey=priority",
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
		Key:      "is_closed",
		Label:    "是否结项",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "(CASE WHEN p.closed_date IS NOT NULL THEN 'true' ELSE 'false' END)",
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=project&fieldKey=is_closed",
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
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			// BatchGetProjects 聚合 projectClosed（bool → dict key "true"/"false"）。
			JsonPath: "$.projectClosed",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "is_closed"},
			DictKey:  "is_closed",
		},
	},
	{
		Key:      "initiator_business",
		Label:    "发起业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{Expression: "p.business_id"},
			LeafAlias:    "p_initiator_business_leaf",
			ParentAlias:  "p_initiator_business_parent",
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
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
			Columnable: false,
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
			JsonPath: "$.businessId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeBusinessLine},
			DictKey:  "initiator_business",
		},
	},
	{
		Key:      "collaborator_business",
		Label:    "协作业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: ProjectBusinessResolver{Alias: "pb"},
			LeafAlias:    "p_collaborator_business_leaf",
			ParentAlias:  "p_collaborator_business_parent",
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
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpContainsAllMeta,
				operator.OpNotContainsAllMeta,
				operator.OpSetEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			// BatchGetProjects 已过滤掉发起/主导业务线，仅保留协作业务线 ID。
			JsonPath: "$.businessIds[*]",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeBusinessLine},
			DictKey:  "collaborator_business",
		},
	},
	{
		Key:      "project_source",
		Label:    "项目来源",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.project_source"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=project&fieldKey=project_source",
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
			JsonPath: "$.projectSource",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "project_source"},
			DictKey:  "project_source",
		},
	},
	{
		Key:      "positioning",
		Label:    "项目定位",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.positioning"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpNotContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
	},
	{
		Key:      "planned_closed_date",
		Label:    "计划结项时间",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.planned_closed_date"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.plannedClosedDate",
		},
	},
	{
		Key:      "delivery_date",
		Label:    "交付时间",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.planned_delivery_date"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.plannedDeliveryDate",
		},
	},
	{
		Key:      "created_at",
		Label:    "创建时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.created_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Operators: operator.TemporalOperators(),
		},
	},
	{
		Key:      "updated_at",
		Label:    "更新时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.updated_at"},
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
		Key:      "pmo",
		Label:    "PMO",
		DataType: fieldtype.FieldUser,
		Resolver: ProjectRoleMemberResolver{RoleKey: "PMO"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
				operator.OpNotEqualsMeta,
				operator.OpAllNotInMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.members[roleKey=PMO].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "pmo",
		},
	},
	{
		Key:      "pdo",
		Label:    "PDO",
		DataType: fieldtype.FieldUser,
		Resolver: ProjectRoleMemberResolver{RoleKey: "PDO"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
				operator.OpNotEqualsMeta,
				operator.OpAllNotInMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.members[roleKey=PDO].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "pdo",
		},
	},
	{
		Key:      "to",
		Label:    "TO",
		DataType: fieldtype.FieldUser,
		Resolver: ProjectRoleMemberResolver{RoleKey: "TO"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
				operator.OpNotEqualsMeta,
				operator.OpAllNotInMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.members[roleKey=TO].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "to",
		},
	},
	{
		Key:      "qco",
		Label:    "QCO",
		DataType: fieldtype.FieldUser,
		Resolver: ProjectRoleMemberResolver{RoleKey: "QCO"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
				operator.OpNotEqualsMeta,
				operator.OpAllNotInMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.members[roleKey=QCO].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "qco",
		},
	},
	{
		Key:      "project_cycle_days",
		Label:    "项目周期（天）",
		DataType: fieldtype.FieldOther,
		// 交付时间-立项时间，按闭区间天数口径（差值 + 1），与前端展示逻辑一致。
		Resolver: queryengine.DirectColumnResolver{Expression: "((p.planned_delivery_date - p.approval_date) + 1)"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: true,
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
	},
	{
		Key:      "benefit_achievement",
		Label:    "收益达成",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.benefit_achievement"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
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
			JsonPath: "$.benefitAchievement",
		},
	},
	{
		Key:      "business_goal",
		Label:    "业务目标",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.business_goal"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpNotContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
	},
	{
		Key:      "background",
		Label:    "项目背景",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.background"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpNotContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
	},
	{
		Key:      "scope",
		Label:    "项目范围",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.include_scope"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpNotContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
	},
	{
		Key:      "created_by",
		Label:    "创建人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.created_by"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Groupable: true,
			Operators: []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpInMeta, operator.OpAllNotInMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta},
		},
	},
	{
		Key:      "mine_created",
		Label:    "我创建的",
		DataType: fieldtype.FieldMine,
		Resolver: queryengine.DirectColumnResolver{Expression: "p.created_by"},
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
		Resolver: MineParticipatedProjectResolver{},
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
		Resolver: MineWatchingProjectResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
			},
		},
	},
}
