package queryengine

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

type FieldResolver interface {
	Resolve(ctx ResolveContext) (*ResolvedField, error)
}

// FilterSQLResolver 可选：筛选不要走 Resolve()+JOIN 再套 operator（一对多会把 all_not_in / is_empty 算错）。
// Search 应对该类型走 EXISTS / NOT EXISTS。
type FilterSQLResolver interface {
	BuildFilterSQL(ctx ResolveContext, op operator.OperatorType, value any) (string, []any, error)
}

// ResolvedField 是 resolver 对“字段如何落到 SQL”的最终描述。
type ResolvedField struct {
	// Expression 是 SQL Builder 消费的核心表达式，不仅是“列名”：
	// 1) 过滤：在 buildFilterSQL 中传给 operator.Build(expression, value) 生成 WHERE 条件。
	// 2) 分组：多数字段在 /query/groups 的 groupBy 阶段进入 SELECT/GROUP BY。
	//    业务线层级字段例外：groups 使用叶子优先 UUID 表达式（缺失回退基列），不直接用本 Expression
	//   （BusinessHierarchyResolver.Expression 当前是按 name 的排序口径）。
	// 3) 排序：在 Search 的 sort 阶段进入 ORDER BY expr。
	//    若 SortExpression 非空，排序优先使用 SortExpression，且不注入 Joins。
	// 4) 默认条件：在 buildDefaultFilterSQL 中作为默认 WHERE 片段（可带 ? 占位符）。
	// 因此当单列无法表达业务语义时，Expression 可以是函数、子查询或复合表达式。
	Expression string `json:"expression"`
	Joins      []Join `json:"joins"`
	// SortExpression 可选。一对多关联字段排序时应提供关联子查询（如 MIN(user_id)），
	// 避免 JOIN 放大行数后 SELECT DISTINCT r.*, sort_expr 因 sort_expr 不同而压不掉重复主表行。
	SortExpression string `json:"sortExpression,omitempty"`
}

// DirectColumnResolver 用于单表直列字段解析（如 r.title / r.status）。
// 这是最基础、可复用的 resolver，不引入额外 JOIN。
type DirectColumnResolver struct {
	Expression string `json:"expression"`
}

func (r DirectColumnResolver) Resolve(ctx ResolveContext) (*ResolvedField, error) {
	if r.Expression == "" {
		return nil, fmt.Errorf("direct column expression is empty")
	}
	return &ResolvedField{
		Expression: r.Expression,
	}, nil
}

// TimezoneDateResolver 将任意时间列表达式转换为指定时区的自然日表达式（date）。
// 常用于业务语义是“日期”的 timestamptz 字段筛选/分组（如 expected_release_at）。
type TimezoneDateResolver struct {
	BaseResolver FieldResolver `json:"-"`
	Timezone     string        `json:"timezone"`
}

func (r TimezoneDateResolver) Resolve(ctx ResolveContext) (*ResolvedField, error) {
	if r.BaseResolver == nil {
		return nil, fmt.Errorf("timezone date base resolver is nil")
	}
	base, err := r.BaseResolver.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	if base == nil || strings.TrimSpace(base.Expression) == "" {
		return nil, fmt.Errorf("timezone date base expression is empty")
	}
	tz := strings.TrimSpace(r.Timezone)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	if strings.Contains(tz, "'") {
		return nil, fmt.Errorf("timezone contains invalid quote")
	}
	return &ResolvedField{
		Expression: fmt.Sprintf("((%s) AT TIME ZONE '%s')::date", base.Expression, tz),
		Joins:      base.Joins,
	}, nil
}

// BusinessHierarchyResolver 提供业务线层级解析所需的叶子/父级 JOIN 与基础表达式。
// 当前约定：
// - Search filter 层按叶子业务线匹配（逻辑在 query_search_logic.buildBusinessHierarchyCondition）；
// - Query groups 层按叶子业务线分组，不再归并到父级（逻辑在 businessHierarchyGroupExpression）。
type BusinessHierarchyResolver struct {
	BaseResolver FieldResolver `json:"-"`
	LeafAlias    string        `json:"leafAlias"`
	ParentAlias  string        `json:"parentAlias"`
}

type BusinessHierarchyResolved struct {
	BaseExpression   string `json:"baseExpression"`
	LeafExpression   string `json:"leafExpression"`
	ParentExpression string `json:"parentExpression"`
	Joins            []Join `json:"joins"`
}

func (r BusinessHierarchyResolver) ResolveHierarchy(ctx ResolveContext) (*BusinessHierarchyResolved, error) {
	if r.BaseResolver == nil {
		return nil, fmt.Errorf("business hierarchy base resolver is nil")
	}
	base, err := r.BaseResolver.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	if base == nil || base.Expression == "" {
		return nil, fmt.Errorf("business hierarchy base expression is empty")
	}

	leafAlias := r.LeafAlias
	if leafAlias == "" {
		leafAlias = "biz_leaf"
	}
	parentAlias := r.ParentAlias
	if parentAlias == "" {
		parentAlias = leafAlias + "_parent"
	}

	joins := make([]Join, 0, len(base.Joins)+2)
	joins = append(joins, base.Joins...)
	joins = append(joins,
		Join{
			Type:  "LEFT",
			Table: "business",
			Alias: leafAlias,
			On:    fmt.Sprintf("%s.id::text = (%s)::text AND %s.deleted_at IS NULL", leafAlias, base.Expression, leafAlias),
		},
		Join{
			Type:  "LEFT",
			Table: "business",
			Alias: parentAlias,
			On:    fmt.Sprintf("%s.id = %s.parent_id AND %s.deleted_at IS NULL", parentAlias, leafAlias, parentAlias),
		},
	)

	return &BusinessHierarchyResolved{
		BaseExpression:   fmt.Sprintf("(%s)::text", base.Expression),
		LeafExpression:   fmt.Sprintf("%s.name", leafAlias),
		ParentExpression: fmt.Sprintf("%s.name", parentAlias),
		Joins:            joins,
	}, nil
}

func (r BusinessHierarchyResolver) Resolve(ctx ResolveContext) (*ResolvedField, error) {
	hierarchy, err := r.ResolveHierarchy(ctx)
	if err != nil {
		return nil, err
	}
	// 排序表达式：直接按业务线名称排序，不区分一级/二级。
	expr := fmt.Sprintf("COALESCE(NULLIF(%s, ''), '')", hierarchy.LeafExpression)
	return &ResolvedField{
		Expression: expr,
		Joins:      hierarchy.Joins,
	}, nil
}

// ResolveGroupField allows grouping to use a business value instead of a search expression.
func ResolveGroupField(resolver FieldResolver, ctx ResolveContext) (*ResolvedField, error) {
	if grouped, ok := resolver.(interface {
		ResolveGroup(ResolveContext) (*ResolvedField, error)
	}); ok {
		return grouped.ResolveGroup(ctx)
	}
	return resolver.Resolve(ctx)
}
