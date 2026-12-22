package requirement

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine"
)

// UserResolver 表示 requirement 与 users 的关联解析器。
// Expression 通过入参传入
type UserResolver struct {
	Expression string `json:"expression"`
}

func (r UserResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}

	return &queryengine.ResolvedField{
		Expression: "rp.user_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "requirement_participants",
				Alias: "rp",
				On:    fmt.Sprintf("%s.id = rp.requirement_id AND rp.deleted_at IS NULL AND upper(coalesce(rp.member_type, 'PARTICIPANT')) IN ('OWNER', 'PARTICIPANT')", alias),
			},
			{
				Type:  "LEFT",
				Table: "users",
				Alias: "u",
				On:    fmt.Sprintf("%s.user_id = u.id", "rp"),
			},
		},
		// 排序用标量子查询，避免多参与人 JOIN 导致列表重复。
		SortExpression: fmt.Sprintf(
			`(SELECT MIN(rp_sort.user_id::text)
			  FROM requirement_participants rp_sort
			  WHERE rp_sort.requirement_id = %s.id
			    AND rp_sort.deleted_at IS NULL
			    AND upper(coalesce(rp_sort.member_type, 'PARTICIPANT')) IN ('OWNER', 'PARTICIPANT'))`,
			alias,
		),
	}, nil
}

// MineParticipatedRequirementResolver 解析“我参与的需求”。
// 口径：参与人(OWNER/PARTICIPANT) OR 创建人。关注者不计入。
// 条件中的占位符参数由 FieldMine 通用构建逻辑注入当前登录用户 ID。
type MineParticipatedRequirementResolver struct{}

func (MineParticipatedRequirementResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	return &queryengine.ResolvedField{
		Expression: fmt.Sprintf("(rp_mine.user_id = ? OR %s.created_by = ?)", alias),
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "requirement_participants",
				Alias: "rp_mine",
				On:    fmt.Sprintf("%s.id = rp_mine.requirement_id AND rp_mine.deleted_at IS NULL AND upper(coalesce(rp_mine.member_type, 'PARTICIPANT')) IN ('OWNER', 'PARTICIPANT')", alias),
			},
		},
	}, nil
}

// MineWatchingRequirementResolver 解析“我关注的需求”。
// 口径：requirement_participants 中 member_type 为 WATCHER。
type MineWatchingRequirementResolver struct{}

func (MineWatchingRequirementResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	return &queryengine.ResolvedField{
		Expression: "rp_watch.user_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "requirement_participants",
				Alias: "rp_watch",
				On:    fmt.Sprintf("%s.id = rp_watch.requirement_id AND rp_watch.deleted_at IS NULL AND upper(coalesce(rp_watch.member_type, '')) = 'WATCHER'", alias),
			},
		},
	}, nil
}

// ProjectResolver 表示 requirement 与 projects 的关联解析器。
// Expression 通过入参传入
type ProjectResolver struct {
	Expression string `json:"expression"`
}

func (r ProjectResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}

	return &queryengine.ResolvedField{
		Expression: "p.id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "projects",
				Alias: "p",
				On:    fmt.Sprintf("%s.project_id = p.id", alias),
			},
		},
	}, nil
}

// SpaceResolver 表示 requirement 与 spaces 的关联解析器（通过 projects 表）。
// 需求本身没有 space_id 字段，需通过 project_id -> projects.space_id 获取。
type SpaceResolver struct{}

func (r SpaceResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}

	return &queryengine.ResolvedField{
		Expression: "p.space_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "projects",
				Alias: "p",
				On:    fmt.Sprintf("%s.project_id = p.id AND p.deleted_at IS NULL", alias),
			},
		},
	}, nil
}

type BugCountResolver struct{}

func (BugCountResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	return &queryengine.ResolvedField{
		Expression: fmt.Sprintf("(SELECT COUNT(*) FROM bugs b WHERE b.requirement_id = %s.id)", alias),
	}, nil
}

// RequirementBusinessLineResolver 按角色读 requirement_business_line。
// 只在 RequirementBusinessReadFromTable=requirement_business_line 时替换旧关联表解析。
type RequirementBusinessLineResolver struct {
	Alias        string `json:"alias"`
	BusinessType string `json:"businessType"`
}

func (r RequirementBusinessLineResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	linkAlias := strings.TrimSpace(r.Alias)
	if linkAlias == "" {
		linkAlias = "rbl"
	}
	businessType := strings.TrimSpace(r.BusinessType)
	if businessType == "" {
		businessType = "COLLABORATION"
	}
	return &queryengine.ResolvedField{
		Expression: linkAlias + ".business_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "requirement_business_line",
				Alias: linkAlias,
				On: fmt.Sprintf("%s.id = %s.requirement_id AND %s.business_type = '%s' AND %s.deleted_at IS NULL",
					alias, linkAlias, linkAlias, businessType, linkAlias),
			},
		},
	}, nil
}

// RequirementBusinessLineScalar 用子查询取单个角色，避免 0/1 行角色把列表放大。
func RequirementBusinessLineScalar(alias, businessType string) string {
	if strings.TrimSpace(alias) == "" {
		alias = "r"
	}
	return fmt.Sprintf(`(SELECT bl.business_id::text
		FROM requirement_business_line bl
		WHERE bl.requirement_id = %s.id
			AND bl.deleted_at IS NULL
			AND bl.business_type = '%s'
		LIMIT 1)`, alias, businessType)
}

// RequirementBusinessResolver 解析需求关联业务线（requirement_business）。
type RequirementBusinessResolver struct {
	Alias string `json:"alias"`
}

func (r RequirementBusinessResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	linkAlias := strings.TrimSpace(r.Alias)
	if linkAlias == "" {
		linkAlias = "rb"
	}
	return &queryengine.ResolvedField{
		Expression: linkAlias + ".business_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "requirement_business",
				Alias: linkAlias,
				On:    fmt.Sprintf("%s.id = %s.requirement_id", alias, linkAlias),
			},
		},
	}, nil
}

// RequirementUserRoleKeyResolver 按角色 key 维度解析需求参与人。
// 关联路径：requirement_participants.role_id -> roles.id，并按 roles.role_key 过滤。
// 注意：roles 侧使用 INNER JOIN，确保 role_key 条件真正参与结果过滤。
type RequirementUserRoleKeyResolver struct {
	Alias     string   `json:"alias"`
	RoleAlias string   `json:"roleAlias"`
	RoleKeys  []string `json:"roleKeys"`
}

func (r RequirementUserRoleKeyResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	memberAlias := strings.TrimSpace(r.Alias)
	if memberAlias == "" {
		memberAlias = "rp_role"
	}
	roleAlias := strings.TrimSpace(r.RoleAlias)
	if roleAlias == "" {
		roleAlias = memberAlias + "_role"
	}
	roleKeys := quotedRoleKeys(r.RoleKeys)
	if len(roleKeys) == 0 {
		roleKeys = "'__NO_ROLE__'"
	}
	return &queryengine.ResolvedField{
		Expression: memberAlias + ".user_id",
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "requirement_participants",
				Alias: memberAlias,
				On:    fmt.Sprintf("%s.id = %s.requirement_id AND %s.deleted_at IS NULL AND upper(coalesce(%s.member_type, 'PARTICIPANT')) IN ('OWNER', 'PARTICIPANT')", alias, memberAlias, memberAlias, memberAlias),
			},
			{
				Type:  "INNER",
				Table: "roles",
				Alias: roleAlias,
				On: fmt.Sprintf(
					"%s.role_id = %s.id AND %s.deleted_at IS NULL AND upper(%s.role_key) IN (%s)",
					memberAlias, roleAlias, roleAlias, roleAlias, roleKeys,
				),
			},
		},
		// 排序用标量子查询（取 MIN user_id），避免多 PD/PMO 等 JOIN 放大行后 DISTINCT 失效。
		SortExpression: fmt.Sprintf(
			`(SELECT MIN(rp_sort.user_id::text)
			  FROM requirement_participants rp_sort
			  INNER JOIN roles role_sort
			    ON rp_sort.role_id = role_sort.id
			   AND role_sort.deleted_at IS NULL
			   AND upper(role_sort.role_key) IN (%s)
			  WHERE rp_sort.requirement_id = %s.id
			    AND rp_sort.deleted_at IS NULL
			    AND upper(coalesce(rp_sort.member_type, 'PARTICIPANT')) IN ('OWNER', 'PARTICIPANT'))`,
			roleKeys, alias,
		),
	}, nil
}

// InvolvedRolesResolver 解析需求涉及的角色 key。
// 口径：requirement_participants 中任一参与人对应的 roles.role_key 命中即视为涉及该角色。
// Expression 暴露为 upper(role_key)，配合 in / all_not_in 做多值筛选。
type InvolvedRolesResolver struct {
	Alias     string `json:"alias"`
	RoleAlias string `json:"roleAlias"`
}

func (r InvolvedRolesResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	memberAlias := strings.TrimSpace(r.Alias)
	if memberAlias == "" {
		memberAlias = "rp_involved"
	}
	roleAlias := strings.TrimSpace(r.RoleAlias)
	if roleAlias == "" {
		roleAlias = memberAlias + "_role"
	}
	return &queryengine.ResolvedField{
		Expression: fmt.Sprintf("upper(btrim(%s.role_key))", roleAlias),
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "requirement_participants",
				Alias: memberAlias,
				On:    fmt.Sprintf("%s.id = %s.requirement_id AND %s.deleted_at IS NULL AND upper(coalesce(%s.member_type, 'PARTICIPANT')) IN ('OWNER', 'PARTICIPANT')", alias, memberAlias, memberAlias, memberAlias),
			},
			{
				Type:  "LEFT",
				Table: "roles",
				Alias: roleAlias,
				On: fmt.Sprintf(
					"%s.role_id = %s.id AND %s.deleted_at IS NULL",
					memberAlias, roleAlias, roleAlias,
				),
			},
		},
		SortExpression: fmt.Sprintf(
			`(SELECT MIN(upper(btrim(role_sort.role_key)))
			  FROM requirement_participants rp_sort
			  LEFT JOIN roles role_sort
			    ON rp_sort.role_id = role_sort.id
			   AND role_sort.deleted_at IS NULL
			  WHERE rp_sort.requirement_id = %s.id
			    AND rp_sort.deleted_at IS NULL
			    AND upper(coalesce(rp_sort.member_type, 'PARTICIPANT')) IN ('OWNER', 'PARTICIPANT'))`,
			alias,
		),
	}, nil
}

func quotedRoleKeys(roleKeys []string) string {
	items := make([]string, 0, len(roleKeys))
	for _, roleKey := range roleKeys {
		key := strings.ToUpper(strings.TrimSpace(roleKey))
		if key == "" {
			continue
		}
		items = append(items, "'"+key+"'")
	}
	return strings.Join(items, ",")
}

// CurrentVisibleNodeResolver 解析「当前可见节点 / 需求状态」分组与筛选表达式。
//
// 取值口径（必须与 query_search_logic.buildCurrentVisibleNodeStatusCondition 一致）：
//   - 需求整体已完成 / 已终止 → 固定映射为 completed / terminated
//     （避免终态需求的 current_visible_node_id 仍指向旧模板节点，把残留 status_text 算进进行中组）
//   - 信息/质量审查环节 → 设计中；其余按实际流程定位节点后映射模板 status_text。
//
// 不依赖历史 current_visible_node_id，列表/详情复用同一表达式。
//
// /query/groups 直接消费本 Expression；/query/search 对模板文案筛选取值相同，并额外保留
// 对 completed/terminated/in_progress 枚举的混合过滤逻辑。
type CurrentVisibleNodeResolver struct{}

func (CurrentVisibleNodeResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	// The manual follow-up is an instance node created by the skipped development flow.
	manualStatus := fmt.Sprintf(`WHEN rn_visible.node_code = %[1]s.extra #>> '{lifecycle,developmentFlow,manualCard}'
				AND %[1]s.template_id::text = %[1]s.extra #>> '{lifecycle,developmentFlow,templateId}'
				AND (%[1]s.extra #>> '{lifecycle,developmentFlow,skipped}' = 'true'
					OR jsonb_typeof(%[1]s.extra #> '{lifecycle,developmentFlow,previousStatuses}') = 'object'
					AND %[1]s.extra #> '{lifecycle,developmentFlow,previousStatuses}' <> '{}'::jsonb)
				THEN rn_visible.title`, alias)
	// 一次 SQL 内计算有效节点并关联模板，避免应用层逐条请求。
	// 注意：requirement_phases 和 requirement_template_phases 是独立表，ID 不可直接匹配，
	// 需通过 phase_code + template_id 关联。
	statusExpr := fmt.Sprintf(
		`(CASE
			WHEN %s.status = 'DONE' THEN 'completed'
			WHEN %s.status = 'TERMINATED' THEN 'terminated'
			WHEN %s.status = 'SUSPENDED' THEN 'suspended'
			WHEN %s THEN '设计中'
			%s
			ELSE %s
		END)`,
		alias, alias, alias, requirementstatus.ReviewPendingSQL("rn_visible"), manualStatus, requirementstatus.SQL("rtn_visible.status_text"),
	)
	// 仅排序时转换为固定流程序号；筛选、分组仍消费原状态值。
	if ctx.SortDirection != "" {
		statusExpr = requirementStatusSortSQL(statusExpr)
	}
	return &queryengine.ResolvedField{
		Expression: statusExpr,
		Joins: []queryengine.Join{
			{
				Type:  "LEFT",
				Table: "requirement_nodes",
				Alias: "rn_visible",
				On:    fmt.Sprintf("rn_visible.id = %s AND rn_visible.deleted_at IS NULL", requirementstatus.EffectiveNodeSQL(alias)),
			},
			{
				Type:  "LEFT",
				Table: "requirement_phases",
				Alias: "rp_visible",
				On:    "rp_visible.id = rn_visible.requirement_phase_id AND rp_visible.deleted_at IS NULL",
			},
			{
				Type:  "LEFT",
				Table: "requirement_template_phases",
				Alias: "rtp_visible",
				On:    fmt.Sprintf("rtp_visible.template_id = %s.template_id AND rtp_visible.deleted_at IS NULL AND rtp_visible.phase_code = rp_visible.phase_code", alias),
			},
			{
				Type:  "LEFT",
				Table: "requirement_template_nodes",
				Alias: "rtn_visible",
				On:    "rtn_visible.template_phase_id = rtp_visible.id AND rtn_visible.deleted_at IS NULL AND rtn_visible.node_code = rn_visible.node_code",
			},
		},
	}, nil
}

func (r InvolvedRolesResolver) BuildFilterSQL(ctx queryengine.ResolveContext, op operator.OperatorType, value any) (string, []any, error) {
	resolved, err := r.Resolve(ctx)
	if err != nil {
		return "", nil, err
	}
	alias := ctx.ResourceAlias
	if alias == "" {
		alias = "r"
	}
	from := "requirements " + alias + "_roles_source"
	for _, join := range resolved.Joins {
		from += " " + join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + strings.ReplaceAll(join.On, alias+".id", alias+"_roles_source.id")
	}
	expr := "NULLIF(" + resolved.Expression + ", '')"
	source := "SELECT " + expr + " AS value FROM " + from + " WHERE " + alias + "_roles_source.id = " + alias + ".id"
	if operator.IsCollectionOperator(op) {
		return queryengine.BuildCollectionFilterSQL(source, op, value)
	}
	switch op {
	case operator.OpIsEmpty:
		return "NOT EXISTS (SELECT 1 FROM (" + source + ") role_values WHERE value IS NOT NULL)", nil, nil
	case operator.OpIsNotEmpty:
		return "EXISTS (SELECT 1 FROM (" + source + ") role_values WHERE value IS NOT NULL)", nil, nil
	}
	negative := op == operator.OpAllNotIn
	positive := op
	if negative {
		positive = operator.OpIn
	}
	impl, ok := operator.GetOperator(positive)
	if !ok {
		return "", nil, fmt.Errorf("unsupported role operator %s", op)
	}
	predicate, args, err := impl.Build("value", value)
	if err != nil {
		return "", nil, err
	}
	sql := "EXISTS (SELECT 1 FROM (" + source + ") role_values WHERE " + predicate + ")"
	if negative {
		sql = "NOT " + sql
	}
	return sql, args, nil
}

// requirementStatusSortSQL 仅用于视图排序，不修改已有状态映射、筛选或分组取值。
// 整套状态共用同一个序号，ASC / DESC 统一反转；空值由查询引擎 NULLS LAST 处理。
func requirementStatusSortSQL(expr string) string {
	states := []string{"新建", "设计中", "待评审", "排期中", "开发中", "测试中", "预发测试中", "发布中"}
	unknown, completed, terminated := 8, 9, 10
	var sql strings.Builder
	sql.WriteString("(CASE " + expr)
	for rank, status := range states {
		fmt.Fprintf(&sql, " WHEN '%s' THEN %d", status, rank)
	}
	fmt.Fprintf(&sql, " WHEN 'completed' THEN %d WHEN 'terminated' THEN %d ELSE %d END)", completed, terminated, unknown)
	return fmt.Sprintf("(CASE WHEN %s IS NULL THEN NULL ELSE %s END)", expr, sql.String())
}
