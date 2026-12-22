package requirement

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

var RequirementResource = queryengine.Resource{
	Entity:        "requirement",
	Label:         "需求",
	Table:         "requirements",
	Alias:         "r",
	Fields:        RequirementFields,
	DefaultFields: DefaultFields,
}

var DefaultFields = []*queryengine.Field{
	// 主表固有软删条件：仅查询未删除需求。
	{
		Key:      "requirement_not_deleted",
		Label:    "需求软删过滤",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "r.deleted_at IS NULL",
		},
	},
	{
		Key:      "space_id",
		Label:    "空间隔离默认条件",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "r.project_id in (select id from projects where deleted_at is null and space_id = ?)",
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

var RequirementFields = append([]*queryengine.Field{
	{
		Key:           "requirement_no",
		Label:         "需求编号",
		DataType:      fieldtype.FieldText,
		Resolver:      queryengine.DirectColumnResolver{Expression: "r.requirement_no"},
		Capability:    queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Columnable: true, Groupable: true, Operators: []operator.OperatorMeta{operator.OpContainsMeta, operator.OpNotContainsMeta, operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}},
		ColumnDisplay: &queryengine.ColumnDisplay{JsonPath: "$.requirementNo"},
	},
	{
		Key:      "title",
		Label:    "需求名称",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.WorkItemTitleResolver{DefaultAlias: "r", NumberColumn: "requirement_no"},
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
		Key:      "current_visible_node",
		Label:    "需求状态",
		DataType: fieldtype.FieldEnum,
		Resolver: CurrentVisibleNodeResolver{},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=current_visible_node",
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
			// 组头 / 列原始值即状态文案；用 identity 字典占位，与 search.dicts 形态对齐。
			JsonPath: "$.statusText",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeIdentity},
			DictKey:  "current_visible_node",
		},
	},
	{
		Key:      "priority",
		Label:    "优先级",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.priority"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=priority",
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
		Key:      "user",
		Label:    "参与人",
		DataType: fieldtype.FieldUser,
		Resolver: UserResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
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
	},
	{
		Key:      "watcher",
		Label:    "关注人",
		DataType: fieldtype.FieldUser,
		Resolver: MineWatchingRequirementResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Groupable: true, Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta, operator.OpNotEqualsMeta,
				operator.OpInMeta, operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.watchers[*].id",
			DictKey:  "watcher",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
		},
	},

	{
		Key:      "created_at",
		Label:    "创建时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.created_at"},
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
		Resolver: queryengine.DirectColumnResolver{Expression: "r.updated_at"},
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
		Key:      "project",
		Label:    "所属项目",
		DataType: fieldtype.FieldEnum,
		Resolver: ProjectResolver{},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/projects?spaceId={spaceId}",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.data.list[*]",
				ValuePath:       "id",
				DisplayNamePath: "name",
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
			// 原始值为 projectId；展示名走 dicts.project（search / groups 共用）。
			JsonPath: "$.projectId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeProject},
			DictKey:  "project",
		},
	},
	{
		Key:      "iteration",
		Label:    "所属迭代",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.IterationColumnResolver{Expression: "r.iteration_id"},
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
			Columnable: true,
			// 不等于 / all_not_in 需包含未关联迭代（iteration_id IS NULL）。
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
		Key:      "initiator_business",
		Label:    "发起业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{Expression: "r.business_id"},
			LeafAlias:    "r_initiator_business_leaf",
			ParentAlias:  "r_initiator_business_parent",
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
		Key:      "lead_business",
		Label:    "主导业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{Expression: "r.lead_business_id"},
			LeafAlias:    "r_lead_business_leaf",
			ParentAlias:  "r_lead_business_parent",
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
		Key:      "collaborator_business",
		Label:    "协作业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: RequirementBusinessResolver{Alias: "rb"},
			LeafAlias:    "r_collaborator_business_leaf",
			ParentAlias:  "r_collaborator_business_parent",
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
			JsonPath: "$.businessIds[*]",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeBusinessLine},
			DictKey:  "collaborator_business",
		},
	},
	{
		Key:      "status",
		Label:    "状态",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "(CASE WHEN r.status = 'DONE' THEN 'completed' WHEN r.status = 'TERMINATED' THEN 'terminated' WHEN r.status = 'SUSPENDED' THEN 'suspended' ELSE 'in_progress' END)",
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=status",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.items[*]",
				ValuePath:       "value",
				DisplayNamePath: "displayName",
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
			JsonPath: "$.status",
		},
	},
	{
		Key:      "pd",
		Label:    "PD",
		DataType: fieldtype.FieldUser,
		Resolver: RequirementUserRoleKeyResolver{Alias: "rp_pd", RoleAlias: "role_pd", RoleKeys: []string{"PD"}},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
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
			JsonPath: "$.members[roleKey=PD].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "pd",
		},
	},
	{
		Key:      "pmo",
		Label:    "PMO",
		DataType: fieldtype.FieldUser,
		Resolver: RequirementUserRoleKeyResolver{Alias: "rp_pmo", RoleAlias: "role_pmo", RoleKeys: []string{"PMO", "PM"}},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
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
			JsonPath: "$.members[roleKey=PMO|PM].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "pmo",
		},
	},
	{
		Key:      "qc",
		Label:    "QC",
		DataType: fieldtype.FieldUser,
		Resolver: RequirementUserRoleKeyResolver{Alias: "rp_qc", RoleAlias: "role_qc", RoleKeys: []string{"QC", "QCO"}},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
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
			JsonPath: "$.members[roleKey=QC|QCO].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "qc",
		},
	},
	{
		Key:      "ui",
		Label:    "UI",
		DataType: fieldtype.FieldUser,
		Resolver: RequirementUserRoleKeyResolver{Alias: "rp_ui", RoleAlias: "role_ui", RoleKeys: []string{"UI"}},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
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
			JsonPath: "$.members[roleKey=UI].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "ui",
		},
	},
	{
		Key:      "dev",
		Label:    "Dev",
		DataType: fieldtype.FieldUser,
		Resolver: RequirementUserRoleKeyResolver{Alias: "rp_dev", RoleAlias: "role_dev", RoleKeys: []string{"DEV"}},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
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
			JsonPath: "$.members[roleKey=DEV].users[*].userId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "dev",
		},
	},
	{
		Key:      "actual_proposer",
		Label:    "实际提出人",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "(r.extra::jsonb->'lifecycle'->>'actualProposer')"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.actualProposer",
		},
	},
	{
		Key:      "requirement_creator",
		Label:    "创建人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.created_by"},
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
			// 原始值为 creatorId；展示名走 dicts.requirement_creator（search / groups 共用）。
			JsonPath: "$.creatorId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "requirement_creator",
		},
	},
	{
		Key:      "expected_release_at",
		Label:    "预计上线时间",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.TimezoneDateResolver{
			BaseResolver: queryengine.DirectColumnResolver{Expression: "r.expected_release_at"},
			Timezone:     "Asia/Shanghai",
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
			Columnable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpBetweenMeta,
				operator.OpGteMeta,
				operator.OpLteMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.expectedGoLive",
		},
	},
	{
		Key:      "released_date",
		Label:    "发布时间",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.released_date"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.releasedDate",
		},
	},
	{
		Key:      "fe_expected_release_date",
		Label:    "FE 期望发布日期",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.fe_expected_release_date"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.feExpectedReleaseDate",
		},
	},
	{
		Key:      "app_expected_release_date",
		Label:    "APP 期望发布日期",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.app_expected_release_date"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.appExpectedReleaseDate",
		},
	},
	{
		Key:      "server_expected_release_date",
		Label:    "服务端期望发布日期",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.server_expected_release_date"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.serverExpectedReleaseDate",
		},
	},
	{
		Key:      "released_at",
		Label:    "实际发布时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.released_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.releasedAt",
		},
	},
	{
		Key:      "completed_at",
		Label:    "完成时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.completed_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.completedAt",
		},
	},
	{
		// 仅列展示：列表从 BatchGetRequirementItems 的 nodeSchedules 直出，不参与筛/排/搜/分组。
		Key:      "node_schedules",
		Label:    "需求排期",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.id"},
		Capability: queryengine.FieldCapability{
			Filterable: false, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Columnable: true,
			Operators:  nil,
		},
		// 前端单独展示，不会直接读取 $.nodeSchedules
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.nodeSchedules",
		},
	},
	{
		Key:      "proposed_at",
		Label:    "需求实际提出时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.proposed_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			Operators:  operator.TemporalOperators(),
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.proposedAt",
		},
	},
	{
		Key:      "description",
		Label:    "需求描述",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.RichTextResolver{Expression: "r.description"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpNotContainsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
	},
	{
		Key:      "involved_roles",
		Label:    "涉及角色",
		DataType: fieldtype.FieldEnum,
		Resolver: InvolvedRolesResolver{Alias: "rp_involved", RoleAlias: "role_involved"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=involved_roles",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.items[*]",
				ValuePath:       "value",
				DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: true, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpContainsAllMeta,
				operator.OpNotContainsAllMeta,
				operator.OpSetEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
	},
	{
		Key:      "mine_participated",
		Label:    "我参与的",
		DataType: fieldtype.FieldMine,
		Resolver: MineParticipatedRequirementResolver{},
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
		Resolver: MineWatchingRequirementResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
			},
		},
	},
	{
		Key:      "mine_created",
		Label:    "我创建的",
		DataType: fieldtype.FieldMine,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.created_by"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
			},
		},
	},
	{
		Key:      "summary",
		Label:    "摘要",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "r.summary"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Columnable: true, Editable: true,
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
			JsonPath: "$.summary",
		},
	},
	{
		Key:      "tags",
		Label:    "标签",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.ManyToManyIDResolver{
			BindingTable: "requirement_tags",
			BindingAlias: "rt_tags",
			OwnerColumn:  "requirement_id",
			ValueColumn:  "tag_id",
			TargetTable:  "tags",
			TargetAlias:  "tag_tags",
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/tags?spaceId={spaceId}&keyword={keyword}&pageSize=100",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.data.list[*]",
				ValuePath:       "id",
				DisplayNamePath: "name",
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
			JsonPath: "$.tags[*].id",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeTag},
			DictKey:  "tags",
		},
	},
	{
		Key:      "info_review_requirement_type",
		Label:    "分类",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "NULLIF(r.info_review_requirement_type, '')"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=info_review_requirement_type",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true, Groupable: true,
			Columnable:              true,
			NullInclusiveInequality: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta, operator.OpNotEqualsMeta,
				operator.OpInMeta, operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.infoReviewRequirementType",
			DictKey:  "info_review_requirement_type",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "info_review_requirement_type"},
		},
	},
	{
		Key:      "info_review_complexity",
		Label:    "复杂度",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "NULLIF(r.info_review_complexity, '')"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=info_review_complexity",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true, Groupable: true,
			Columnable:              true,
			NullInclusiveInequality: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta, operator.OpNotEqualsMeta,
				operator.OpInMeta, operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.infoReviewComplexity",
			DictKey:  "info_review_complexity",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "info_review_complexity"},
		},
	},
	{
		Key:      "info_review_client_types",
		Label:    "所属端",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.TextArrayResolver{Column: "info_review_client_types", TokenAlias: "req_client_token", SortCodes: []string{"web", "APP", "H5", "BE"}},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=info_review_client_types",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true, Groupable: true,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta, operator.OpNotEqualsMeta,
				operator.OpInMeta, operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.infoReviewClientTypes",
			DictKey:  "info_review_client_types",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "info_review_client_types"},
		},
	},
	{
		Key:      "review_result",
		Label:    "评审结果",
		DataType: fieldtype.FieldEnum,
		Resolver: ReviewResultResolver{},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=review_result",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath: "$.items[*]", ValuePath: "value", DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true, Groupable: true,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta, operator.OpNotEqualsMeta,
				operator.OpInMeta, operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.reviewResult",
			DictKey:  "review_result",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "review_result"},
		},
	},
	{
		Key:      "info_review_sites",
		Label:    "所属站点",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.TextArrayResolver{
			Column:     "info_review_sites",
			TokenAlias: "req_site_token",
			SortCodes:  requirementSiteSortCodes(),
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement&fieldKey=info_review_sites",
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
			JsonPath: "$.infoReviewSites",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "info_review_sites"},
			DictKey:  "info_review_sites",
		},
	},
	{
		Key:      "space_id",
		Label:    "所属空间",
		DataType: fieldtype.FieldEnum,
		Resolver: SpaceResolver{},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/spaces",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.data.list[*]",
				ValuePath:       "id",
				DisplayNamePath: "name",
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
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.spaceId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeSpace},
			DictKey:  "space_id",
		},
	},
	{Key: "requires_translation", Label: "需要翻译", DataType: fieldtype.FieldBoolean, Resolver: queryengine.DirectColumnResolver{Expression: `r.requires_translation`}, Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: true, Groupable: true, Operators: []operator.OperatorMeta{operator.OpEqualsMeta, operator.OpNotEqualsMeta, operator.OpIsEmptyMeta, operator.OpIsNotEmptyMeta}}},
	{
		// 需求 UUID。人员排期查出一批需求后，batchGetVisibleRequirementIDs 用 id/in
		// 复用需求查询的权限过滤，判断当前登录人能看哪些。in 必须保留。
		// 明确不需要在 UI 上展示
		Key:      "id",
		Label:    "需求UUID",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "r.id",
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: false,
			Sortable:  false,
			Groupable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
			},
		},
	},
}, regionalRequirementFields...)

func requirementSiteSortCodes() []string {
	codes := make([]string, len(enums.RequirementSiteOptions))
	for i, option := range enums.RequirementSiteOptions {
		codes[i] = option.Value
	}
	return codes
}
