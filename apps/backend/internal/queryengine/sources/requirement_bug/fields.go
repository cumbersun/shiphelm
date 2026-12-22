package requirement_bug

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	querybug "gateai_aicp/apps/backend/internal/queryengine/sources/bug"
)

var RequirementBugResource = queryengine.Resource{
	Entity:        "requirement_bug",
	Label:         "需求缺陷",
	Table:         "bugs",
	Alias:         "b",
	Fields:        RequirementBugFields,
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
	// 需求范围：只查当前需求下的缺陷。不注入 space_id。
	{
		Key:      "requirement_id",
		Label:    "需求范围默认条件",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "b.requirement_id::text = ?",
		},
	},
}

var RequirementBugFields = []*queryengine.Field{
	{
		Key: "bug_no", Label: "缺陷编号", DataType: fieldtype.FieldText,
		Resolver: querybug.BugNoResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true,
			Operators: []operator.OperatorMeta{operator.OpContainsMeta, operator.OpEqualsMeta, operator.OpNotEqualsMeta},
		},
	},
	{
		Key:        "bug_seq",
		Label:      "缺陷编号",
		DataType:   fieldtype.FieldOther,
		Resolver:   queryengine.DirectColumnResolver{Expression: "b.bug_seq"},
		Capability: queryengine.FieldCapability{Sortable: true, FilterUIVisible: true},
	},
	{
		Key:      "title",
		Label:    "标题",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.title"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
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
		Resolver: queryengine.DirectColumnResolver{Expression: "b.status"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement_bug&fieldKey=status",
			OptionMapping: queryengine.SelectOptionMapping{
				ListPath:        "$.items[*]",
				ValuePath:       "value",
				DisplayNamePath: "displayName",
			},
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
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
		Key:      "severity",
		Label:    "等级",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.severity"},
		ValueProvider: &queryengine.ValueProvider{
			Endpoint: "/api/query/options?entity=requirement_bug&fieldKey=severity",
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
		Key:      "requirement_no",
		Label:    "需求编号",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{
			Expression: `(SELECT r_no.requirement_no
				FROM requirements r_no
				WHERE r_no.id::text = b.requirement_id::text
					AND r_no.deleted_at IS NULL
				LIMIT 1)`,
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpEqualsMeta,
				operator.OpNotEqualsMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.requirementNo",
		},
	},
	{
		Key:      "assignee_user",
		Label:    "经办人",
		DataType: fieldtype.FieldUser,
		Resolver: querybug.AssigneeUserResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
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
		Key:      "created_by",
		Label:    "创建人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.created_by"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.createdById",
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeUser},
			DictKey:  "created_by",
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
		Key:      "mine_assigned",
		Label:    "我经办的",
		DataType: fieldtype.FieldMine,
		Resolver: MineAssignedBugResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: false,
			Groupable: false, Aggregatable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
			},
		},
	},
	{
		Key:      "created_at",
		Label:    "创建时间",
		DataType: fieldtype.FieldTimestamptz,
		Resolver: queryengine.DirectColumnResolver{Expression: "b.created_at"},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true, Sortable: true,
			Groupable: false, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpBetweenMeta,
				operator.OpGteMeta,
				operator.OpLteMeta,
			},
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
			Groupable: false, Aggregatable: false,
			Columnable: true,
			Operators: []operator.OperatorMeta{
				operator.OpBetweenMeta,
				operator.OpGteMeta,
				operator.OpLteMeta,
				operator.OpIsEmptyMeta,
				operator.OpIsNotEmptyMeta,
			},
		},
		ColumnDisplay: &queryengine.ColumnDisplay{
			JsonPath: "$.updatedAt",
		},
	},
}
