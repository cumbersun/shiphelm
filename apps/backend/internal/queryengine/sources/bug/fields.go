/*
 * @file internal/queryengine/sources/bug/fields.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner totoro-wbe
 */
package bug

import (
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

var BugResource = queryengine.Resource{
	Entity:        "bug",
	Label:         "缺陷",
	Table:         "bugs",
	Alias:         "b",
	Fields:        BugFields,
	DefaultFields: DefaultFields,
}

var DefaultFields = []*queryengine.Field{
	// 主表固有软删条件：仅查询未删除缺陷。
	{
		Key:      "bug_not_deleted",
		Label:    "缺陷软删过滤",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "b.deleted_at IS NULL",
		},
	},
	// 空间隔离。与 bugs_model.buildWhere 的双分支语义严格一致，两处必须同步改：
	//
	//   (b.space_id = 当前空间)  OR  (b.space_id IS NULL AND 旧的业务线反推)
	//
	// 左边管新数据：F8 之后 Bug 自带 space_id，判定精确；
	// 右边管存量：还没有 space_id 的老数据，可见性与改造前逐字节一致。
	//
	// 原实现只有右边那半（"空间隔离走 primary_business_id ∈ 该 space 下业务线"）。
	// F11 放开业务线必填后，业务线为空的 Bug 在这条读路径上**一条都查不到**——
	// 库里有、接口返回"暂无 BUG"，是最难排查的一类。
	// 2026-08-30 真机 E2E 实测复现：BUG-2308~2311 落库正确（space_id 对、业务线空串），
	// 列表页搜标题却是空结果。
	//
	// 注意这是与 bugs_model 相互独立的第三条读路径（BUG 管理列表的分组/排序/存为视图
	// 走 queryengine），审计 bugs_model 时很容易漏掉它。
	{
		Key:      "space_id",
		Label:    "空间隔离默认条件",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			// 只能出现**一个** ? —— buildDefaultFilterSQL 对默认条件的占位符数量有硬限制，
			// placeholderCount > 1 会直接返回错误让整个查询失败。
			// 所以把空间 ID 先绑进一个单行子查询 s，后面两处都引用 s.sid。
			Expression: `exists (
				select 1 from (select ?::text as sid) s
				where b.space_id::text = s.sid
					or (b.space_id is null and ` + model.BugPrimaryBusinessInSpaceSQL("b.primary_business_id::text", "s.sid") + `)
			)`,
		},
		Capability: queryengine.FieldCapability{Filterable: false, FilterUIVisible: false},
	},
	// 业务线权限：业务线范围 OR 我相关（经办/发现/创建/关注，见 buildAuthBusinessScopeFilter）。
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

var BugFields = []*queryengine.Field{
	// Stable identifier membership is used by fixed query views; it is not a display column.
	{Key: "id", Label: "工作项ID", DataType: fieldtype.FieldText,
		Resolver:   queryengine.DirectColumnResolver{Expression: "b.id"},
		Capability: queryengine.FieldCapability{Filterable: true, FilterUIVisible: false, Operators: []operator.OperatorMeta{operator.OpInMeta}},
	},
	{
		Key:      "bug_no",
		Label:    "BUG 编号",
		DataType: fieldtype.FieldText,
		Resolver: BugNoResolver{},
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
			JsonPath: "$.bugNo",
		},
	},
	{
		Key:      "title",
		Label:    "标题",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.title"},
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
		Key:      "requirement",
		Label:    "关联需求",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.requirement_id"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/requirements?title={title}",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.data.list[*]",
				ValuePath:       "id",
				DisplayNamePath: "title",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Columnable: true,
			// PD：不等于 / all_not_in 需包含未关联需求（requirement_id IS NULL）。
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
			// 原始值为 requirementId；展示名走 dicts.requirement（search / groups 共用）。
			JsonPath: "$.requirementId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeRequirement},
			DictKey:  "requirement",
		},
	},
	{
		Key:      "iteration",
		Label:    "所属迭代",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.IterationColumnResolver{Expression: "b.iteration_id"},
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
		Key:      "status",
		Label:    "状态",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.status"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=status",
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
		Key:      "created_by",
		Label:    "创建人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.created_by"},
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
			// 原始值为 createdById；展示名走 dicts.created_by（search / groups 共用）。
			JsonPath: "$.createdById",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "created_by",
		},
	},
	{
		Key:      "assignee_user",
		Label:    "经办人",
		DataType: fieldtype.FieldUser,
		// 经办人真源：bugs → bug_work_items → work_items.assignee_user_id（可多经办人）。
		Resolver: AssigneeUserResolver{},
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
			JsonPath: "$.assigneeUserIds[*]",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "assignee_user",
		},
	},
	{
		Key:      "severity",
		Label:    "严重程度",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.severity"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=severity",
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
			JsonPath: "$.severity",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "severity"},
			DictKey:  "severity",
		},
	},
	{
		Key:      "bug_type",
		Label:    "类型",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.bug_type"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=bug_type",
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
			JsonPath: "$.bugType",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "bug_type"},
			DictKey:  "bug_type",
		},
	},
	{
		Key:      "client_type",
		Label:    "所属端",
		DataType: fieldtype.FieldEnum,
		// DB 存逗号串（如 "be,android"）：分组按 token 展开；筛选走 EXISTS，避免 JOIN 放大污染 not_equals。
		Resolver: queryengine.CommaSeparatedTextResolver{
			Column:     "client_type",
			TokenAlias: "csv_client_type",
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=client_type",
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
				operator.OpContainsAllMeta,
				operator.OpNotContainsAllMeta,
				operator.OpSetEqualsMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.clientType[*]",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "client_type"},
			DictKey:  "client_type",
		},
	},
	{
		Key:      "primary_business",
		Label:    "主导业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{Expression: "b.primary_business_id"},
			LeafAlias:    "b_primary_business_leaf",
			ParentAlias:  "b_primary_business_parent",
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
			JsonPath: "$.primaryBusinessId",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeBusinessLine},
			DictKey:  "primary_business",
		},
	},
	{
		Key:      "discovery_method",
		Label:    "发现方式",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.discovery_method"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=discovery_method",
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
			JsonPath: "$.discoveryMethod",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "discovery_method"},
			DictKey:  "discovery_method",
		},
	},
	{
		Key:      "discovery_phase",
		Label:    "发现阶段",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.discovery_phase"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=discovery_phase",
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
			JsonPath: "$.discoveryPhase",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "discovery_phase"},
			DictKey:  "discovery_phase",
		},
	},
	{
		Key:      "reproducible",
		Label:    "是否必现",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.reproducible"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=reproducible",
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
			JsonPath: "$.reproducible",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "reproducible"},
			DictKey:  "reproducible",
		},
	},
	{
		Key:      "auto_source",
		Label:    "自动化创建来源",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.auto_source"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=auto_source",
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
			JsonPath: "$.autoSource",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "auto_source"},
			DictKey:  "auto_source",
		},
	},
	{
		Key:      "description",
		Label:    "描述",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.RichTextResolver{Expression: "b.description"},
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
		Key:      "note",
		Label:    "缺陷根因",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.note"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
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
			JsonPath: "$.note",
		},
	},
	{
		Key:      "project",
		Label:    "所属项目",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.project_id"},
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
		Key:      "created_at",
		Label:    "创建时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.created_at"},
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
		Resolver: queryengine.DirectColumnResolver{Expression: "b.updated_at"},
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
		Key:      "resolved_at",
		Label:    "解决时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.resolved_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Operators: operator.TemporalOperators(),
		},
	},
	{
		Key:      "closed_at",
		Label:    "完成时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.closed_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Operators: operator.TemporalOperators(),
		},
	},
	{
		Key:      "resolution_reason",
		Label:    "解决结果",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.resolution ->> 'reason'"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=bug&fieldKey=resolution_reason",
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
			JsonPath: "$.resolution.reason",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeEnum, FieldKey: "resolution_reason"},
			DictKey:  "resolution_reason",
		},
	},
	{
		Key:      "mine_created",
		Label:    "我创建的",
		DataType: fieldtype.FieldMine,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.created_by"},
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
		Resolver: MineParticipatedBugResolver{},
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
		Resolver: MineWatchingBugResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
			},
		},
	},
	{
		Key:      "tags",
		Label:    "标签",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.ManyToManyIDResolver{
			BindingTable: "bug_tags",
			BindingAlias: "bt_tags",
			OwnerColumn:  "bug_id",
			ValueColumn:  "tag_id",
			TargetTable:  "tags",
			TargetAlias:  "bug_tag_dict",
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
}
