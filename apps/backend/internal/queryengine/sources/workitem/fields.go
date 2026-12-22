package workitem

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

var WorkItemResource = queryengine.Resource{
	Entity:        "work_item",
	Label:         "工作项",
	Table:         "work_items",
	Alias:         "wi",
	Fields:        WorkItemFields,
	DefaultFields: DefaultFields,
}

var DefaultFields = []*queryengine.Field{
	// 主表固有软删条件：仅查询未删除工作项。
	{
		Key:      "work_item_not_deleted",
		Label:    "工作项软删过滤",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "wi.deleted_at IS NULL",
		},
	},
	{
		Key:      "space_id",
		Label:    "空间隔离默认条件",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "wi.work_item_type = 'bug' AND EXISTS (select 1 from bug_work_items bwi join bugs b on b.id = bwi.bug_id and b.deleted_at is null join projects p on p.id::text = b.project_id::text and p.deleted_at is null where bwi.work_item_id = wi.id and p.space_id = ?)",
		},
	},
}

var WorkItemFields = []*queryengine.Field{
	{
		Key:      "space",
		Label:    "所属空间",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT p.space_id::text
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				JOIN projects p ON p.id::text = b.project_id::text AND p.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "status",
		Label:    "需求状态",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT r.status
				FROM requirements r
				WHERE r.id::text = COALESCE(
					(SELECT b.requirement_id::text
					 FROM bug_work_items bwi
					 JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
					 WHERE bwi.work_item_id = wi.id
					 LIMIT 1),
					wi.requirement_id
				)
				AND r.deleted_at IS NULL
				LIMIT 1)`,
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
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "assignee_user",
		Label:    "需求经办人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT r.pm_user_id::text
				FROM requirements r
				WHERE r.id::text = COALESCE(
					(SELECT b.requirement_id::text
					 FROM bug_work_items bwi
					 JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
					 WHERE bwi.work_item_id = wi.id
					 LIMIT 1),
					wi.requirement_id
				)
				AND r.deleted_at IS NULL
				LIMIT 1)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "title",
		Label:    "需求名称",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT r.title
				FROM requirements r
				WHERE r.id::text = COALESCE(
					(SELECT b.requirement_id::text
					 FROM bug_work_items bwi
					 JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
					 WHERE bwi.work_item_id = wi.id
					 LIMIT 1),
					wi.requirement_id
				)
				AND r.deleted_at IS NULL
				LIMIT 1)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpNotContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
			},
		},
	},
	{
		Key:      "planned_end_at",
		Label:    "需求排期",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT r.expected_release_at
				FROM requirements r
				WHERE r.id::text = COALESCE(
					(SELECT b.requirement_id::text
					 FROM bug_work_items bwi
					 JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
					 WHERE bwi.work_item_id = wi.id
					 LIMIT 1),
					wi.requirement_id
				)
				AND r.deleted_at IS NULL
				LIMIT 1)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpBetweenMeta,
				operator.OpGteMeta,
				operator.OpLteMeta,
			},
		},
	},
	{
		Key:      "bug_title",
		Label:    "bug标题",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.title
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpNotContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
			},
		},
	},
	{
		Key:      "requirement",
		Label:    "关联需求",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `COALESCE(
				(SELECT b.requirement_id::text
				 FROM bug_work_items bwi
				 JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				 WHERE bwi.work_item_id = wi.id
				 LIMIT 1),
				wi.requirement_id
			)`,
		},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/requirements?spaceId={spaceId}",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.data.list[*]",
				ValuePath:       "id",
				DisplayNamePath: "title",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: true, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "bug_status",
		Label:    "bug状态",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.status
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "bug_created_by",
		Label:    "创建人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.created_by::text
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "bug_assignee_user",
		Label:    "经办人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.assignee_user_id::text
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "severity",
		Label:    "严重程度",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.severity
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "bug_type",
		Label:    "缺陷类型",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.bug_type
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "client_type",
		Label:    "缺陷所属端",
		DataType: fieldtype.FieldEnum,
		// 与 bug.client_type 同语义：逗号串按 token 分组/筛选。
		Resolver: queryengine.CommaSeparatedTextResolver{
			RawExpression: `(SELECT b.client_type
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
			TokenAlias: "csv_wi_client_type",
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
	},
	{
		Key:      "primary_business",
		Label:    "主导业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{
				// 普通 WorkItem/RequirementNode 不拥有业务线；只有 Bug 的自身
				// primaryBusinessId 才能作为该字段的查询值。
				Expression: `(CASE
					WHEN wi.work_item_type = 'bug' THEN (
						SELECT b.primary_business_id::text
						FROM bug_work_items bwi
						JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
						WHERE bwi.work_item_id = wi.id
						LIMIT 1
					)
					ELSE NULL
				END)`,
			},
			LeafAlias:   "wi_primary_business_leaf",
			ParentAlias: "wi_primary_business_parent",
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
			Operators: []operator.OperatorMeta{
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "discovery_method",
		Label:    "发现方式",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.discovery_method
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "discovery_phase",
		Label:    "发现阶段",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.discovery_phase
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "collaborator_business",
		Label:    "协作业务线",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{
				Expression: `(SELECT bb.business_id::text
					FROM bug_work_items bwi
					JOIN bug_business bb ON bb.bug_id = bwi.bug_id AND bb.deleted_at IS NULL
					WHERE bwi.work_item_id = wi.id
					LIMIT 1)`,
			},
			LeafAlias:   "wi_collaborator_business_leaf",
			ParentAlias: "wi_collaborator_business_parent",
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
			Operators: []operator.OperatorMeta{
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "reproducible",
		Label:    "是否必现",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.reproducible
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "auto_source",
		Label:    "自动化创建来源",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.auto_source
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "bug_description",
		Label:    "bug描述",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT b.description
				FROM bug_work_items bwi
				JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				WHERE bwi.work_item_id = wi.id
				LIMIT 1)`,
		},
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
		Key:      "project",
		Label:    "所属项目",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `COALESCE(
				(SELECT b.project_id::text
				 FROM bug_work_items bwi
				 JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				 WHERE bwi.work_item_id = wi.id
				 LIMIT 1)
			)`,
		},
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
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{Key: "description", Label: "任务描述", DataType: fieldtype.FieldText, Resolver: queryengine.DirectColumnResolver{Expression: `wi.description`}},
	{Key: "estimate_days", Label: "预估工时（天）", DataType: fieldtype.FieldNumber, Resolver: queryengine.DirectColumnResolver{Expression: `wi.estimate_days`}},
	{Key: "work_item_planned_start_at", Label: "计划开始日期", DataType: fieldtype.FieldTimestamptz, Resolver: queryengine.DirectColumnResolver{Expression: `wi.planned_start_at`}},
	{Key: "work_item_planned_end_at", Label: "计划结束日期", DataType: fieldtype.FieldTimestamptz, Resolver: queryengine.DirectColumnResolver{Expression: `wi.planned_end_at`}},
}
