package bug

import (
	"fmt"
	"regexp"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

// AssigneeUserResolver 解析 bug 经办人。
// 真源：bugs → bug_work_items → work_items.assignee_user_id（一对多）。
// 不要使用 bugs.assignee_user_id：该列已不是经办人筛选/分组的有效数据源。
type AssigneeUserResolver struct {
	BWIAlias string
	WIAlias  string
}

func (r AssigneeUserResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "b"
	}
	bwiAlias := strings.TrimSpace(r.BWIAlias)
	if bwiAlias == "" {
		bwiAlias = "bwi_assignee"
	}
	wiAlias := strings.TrimSpace(r.WIAlias)
	if wiAlias == "" {
		wiAlias = "wi_assignee"
	}
	return &queryengine.ResolvedField{
		Expression: wiAlias + ".assignee_user_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "bug_work_items",
				Alias: bwiAlias,
				On:    fmt.Sprintf("%s.id = %s.bug_id", alias, bwiAlias),
			},
			{
				Type:  "LEFT",
				Table: "work_items",
				Alias: wiAlias,
				On:    fmt.Sprintf("%s.work_item_id = %s.id AND %s.deleted_at IS NULL", bwiAlias, wiAlias, wiAlias),
			},
		},
		// 排序用标量子查询，避免多经办人 JOIN 放大行后 DISTINCT 压不掉重复 bug。
		SortExpression: fmt.Sprintf(
			`(SELECT MIN(wi_sort.assignee_user_id::text)
			  FROM bug_work_items bwi_sort
			  INNER JOIN work_items wi_sort
			    ON wi_sort.id = bwi_sort.work_item_id
			   AND wi_sort.deleted_at IS NULL
			  WHERE bwi_sort.bug_id = %s.id
			    AND wi_sort.assignee_user_id IS NOT NULL
			    AND btrim(wi_sort.assignee_user_id::text) <> '')`,
			alias,
		),
	}, nil
}

// MineParticipatedBugResolver 解析“我参与的缺陷”。
// 口径：我是发现人 OR 我是经办人（经 bug_work_items→work_items.assignee_user_id）。
// 不含仅关注；条件中的占位符由 FieldMine 注入当前登录用户 ID。
type MineParticipatedBugResolver struct{}

func (MineParticipatedBugResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "b"
	}
	return &queryengine.ResolvedField{
		Expression: fmt.Sprintf(
			"(%s.discoverer_id = ? OR wi_mine.assignee_user_id = ?)",
			alias,
		),
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "bug_work_items",
				Alias: "bwi_mine",
				On:    fmt.Sprintf("%s.id = bwi_mine.bug_id", alias),
			},
			{
				Type:  "LEFT",
				Table: "work_items",
				Alias: "wi_mine",
				On:    "bwi_mine.work_item_id = wi_mine.id AND wi_mine.deleted_at IS NULL",
			},
		},
	}, nil
}

// MineWatchingBugResolver 解析“我关注的缺陷”。
// 口径：bugs.watchers（jsonb 用户 ID 数组）包含当前用户。
type MineWatchingBugResolver struct{}

func (MineWatchingBugResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "b"
	}
	return &queryengine.ResolvedField{
		Expression: fmt.Sprintf("%s.watchers @> to_jsonb(CAST(? AS text))", alias),
	}, nil
}

// BugNoResolver 解析 Bug 编号（bugs.bug_no，形如 BUG-123）。
// 筛选/列展示走 bug_no 字符串；排序走 bug_seq 数值，否则 BUG-999 会排到 BUG-1000 后面。
// 等于/不等于会把输入归一化成 BUG-<n>（去空格、大写、纯数字补前缀），用户不用记格式。
type BugNoResolver struct{}

var _ queryengine.FilterSQLResolver = BugNoResolver{}

func (BugNoResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "b"
	}
	return &queryengine.ResolvedField{
		Expression:     alias + ".bug_no",
		SortExpression: alias + ".bug_seq",
	}, nil
}

func (r BugNoResolver) BuildFilterSQL(ctx queryengine.ResolveContext, op operator.OperatorType, value any) (string, []any, error) {
	resolved, err := r.Resolve(ctx)
	if err != nil {
		return "", nil, err
	}
	opImpl, ok := operator.GetOperator(op)
	if !ok {
		return "", nil, fmt.Errorf("operator %s not implemented", op)
	}
	if op == operator.OpEquals || op == operator.OpNotEquals {
		raw, ok := value.(string)
		if !ok {
			return "", nil, fmt.Errorf("bug_no %s expects string value", op)
		}
		value = normalizeBugNo(raw)
	}
	return opImpl.Build(resolved.Expression, value)
}

var bugNoDigitsOnly = regexp.MustCompile(`^\d+$`)

func normalizeBugNo(raw string) string {
	normalized := strings.ToUpper(strings.TrimSpace(raw))
	if bugNoDigitsOnly.MatchString(normalized) {
		return "BUG-" + normalized
	}
	return normalized
}
