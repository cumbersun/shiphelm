package schedule

import (
	"fmt"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

var ScheduleResource = queryengine.Resource{
	Entity:        "schedule",
	Label:         "排期数据",
	Table:         "work_items",
	Alias:         "wi",
	Fields:        ScheduleFields,
	DefaultFields: DefaultFields,
}

var DefaultFields = []*queryengine.Field{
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
			Expression: "wi.requirement_id in (select id::text from requirements where deleted_at is null and project_id in (select id from projects where deleted_at is null and space_id = ?))",
		},
	},
}

var ScheduleFields = []*queryengine.Field{
	{
		Key:      "keyword",
		Label:    "关键词搜索",
		DataType: fieldtype.FieldKeyword,
		Resolver: KeywordResolver{},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true,
			Sortable: false,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
			},
		},
	},
	{
		Key:      "assignee_user",
		Label:    "经办人",
		DataType: fieldtype.FieldUser,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "wi.assignee_user_id::text",
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true,
			Sortable: false,
			Operators: []operator.OperatorMeta{
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "assignee_group",
		Label:    "经办群组",
		DataType: fieldtype.FieldOther,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "wi.assignee_user_id::text",
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true,
			Sortable: false,
			Operators: []operator.OperatorMeta{
				operator.OpInMeta,
			},
		},
	},
	{
		Key:      "planned_end_at",
		Label:    "计划时间区间",
		DataType: fieldtype.FieldDate,
		Resolver: queryengine.DirectColumnResolver{
			// 区间交叉操作符需要同时提供起止列名，用 : 分隔。
			Expression: "wi.planned_start_at:wi.planned_end_at",
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true,
			Sortable: true,
			Operators: []operator.OperatorMeta{
				operator.OpDateRangeOverlapMeta,
				operator.OpGtMeta,
				operator.OpGteMeta,
				operator.OpLtMeta,
				operator.OpLteMeta,
			},
		},
	},
	{
		Key:      "task_scope",
		Label:    "任务范围",
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "wi.status",
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true,
			Sortable: false,
			Operators: []operator.OperatorMeta{
				operator.OpEqualsMeta,
				operator.OpInMeta,
				operator.OpAllNotInMeta,
			},
		},
	},
	{
		Key:      "title",
		Label:    "任务名称",
		DataType: fieldtype.FieldText,
		Resolver: queryengine.DirectColumnResolver{
			Expression: "wi.title",
		},
		Capability: queryengine.FieldCapability{
			Filterable: true, FilterUIVisible: true,
			Sortable: true,
			Operators: []operator.OperatorMeta{
				operator.OpContainsMeta,
				operator.OpEqualsMeta,
			},
		},
	},
}

// KeywordResolver 关键词搜索 resolver，返回跨表模糊匹配的 EXISTS 子查询模板。
// 模板中的 ? 占位符由 buildFilterSQL 的 FieldKeyword 特判逻辑用 value 填充。
type KeywordResolver struct{}

func (KeywordResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	return &queryengine.ResolvedField{
		Expression: fmt.Sprintf(`EXISTS (
			SELECT 1 FROM users u_kw
			WHERE u_kw.deleted_at IS NULL
			  AND (u_kw.username ILIKE ? OR u_kw.user_key ILIKE ?)
			  AND u_kw.id::text = wi.assignee_user_id
			UNION ALL
			SELECT 1 FROM requirements r_kw
			WHERE r_kw.deleted_at IS NULL
			  AND r_kw.title ILIKE ?
			  AND r_kw.id::text = COALESCE(
				  (SELECT b.requirement_id::text
				   FROM bug_work_items bwi
				   JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL
				   WHERE bwi.work_item_id = wi.id
				   LIMIT 1),
				  wi.requirement_id::text
			  )
			UNION ALL
			SELECT 1 FROM work_items wi_kw
			WHERE wi_kw.deleted_at IS NULL
			  AND wi_kw.title ILIKE ?
			  AND wi_kw.id = wi.id
			UNION ALL
			SELECT 1 FROM bug_work_items bwi_kw
			JOIN bugs b_kw ON b_kw.id = bwi_kw.bug_id AND b_kw.deleted_at IS NULL
			WHERE b_kw.title ILIKE ?
			  AND bwi_kw.work_item_id = wi.id
		)`),
	}, nil
}
