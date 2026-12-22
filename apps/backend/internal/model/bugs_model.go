package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ BugsModel = (*customBugsModel)(nil)

type (
	BugsModel interface {
		bugsModel
		withSession(session sqlx.Session) BugsModel
		Insert(ctx context.Context, data *Bugs) (sql.Result, error)
		Update(ctx context.Context, data *Bugs) error
		FindList(ctx context.Context, filter BugsFilter, offset, limit int) ([]*Bugs, int64, error)
		Summary(ctx context.Context, filter BugsFilter, currentUserID string) (*BugsSummary, error)
		CountGrouped(ctx context.Context, filter BugsFilter) ([]BugsGroupCount, error)
		FindByRequirementID(ctx context.Context, requirementID string) ([]*Bugs, error)
		FindByIDs(ctx context.Context, ids []string) ([]*Bugs, error)
		SoftDelete(ctx context.Context, id string) error
	}

	BugsFilter struct {
		ProjectId         string
		RequirementId     string
		Status            string
		Severity          string
		BugType           string
		ClientType        string
		DiscoveryMethod   string
		DiscoveryPhase    string
		PrimaryBusinessId string
		AssigneeId        string
		DiscovererId      string
		// CreatedById 是显式的"创建人="等值过滤（AND 语义），与下面 CurrentUserID 驱动的
		// "我能看到的范围"OR 权限块是两回事——后者决定可见性，前者是用户主动指定的过滤条件。
		CreatedById  string
		Keyword      string
		ResolveQuery string
		Note         string
		SortBy       string
		SortOrder    string
		StableOrder  bool // Break equal sort values by id for paginated Agent queries.
		// Mine=true 等价于 assigneeUserId=当前用户 OR discovererId=当前用户
		CurrentUserID string
		NotInStatus   string // 逗号分隔，排除的状态
		// BusinessIDs 权限范围过滤：主导 OR 协作 OR 关联需求的业务线
		// nil=不过滤，空slice=返回空，非空=按范围过滤
		BusinessIDs []string
		// SpaceBusinessIDs 来自 spaceId 转换的业务线，作为硬性约束，与个人权限 OR 块 AND
		SpaceBusinessIDs []string
		// SpaceID 当前查询的空间（F9）。仅在 SpaceFilterEnabled=true 时参与过滤，
		// 此时它优先于 SpaceBusinessIDs：Bug 自己写了 space_id 就按它判，
		// 没写（存量）才回退到业务线推断。
		SpaceID string
		// SpaceFilterEnabled 由 BugLogic.bugSpaceFilterEnabled() 提供，现恒为 true
		// （原 Nacos 开关已写死，理由见该函数注释）。字段保留是为了让 buildWhere
		// 的两套语义仍可在单测里分别构造与断言——这是它现在唯一的用途。
		SpaceFilterEnabled bool

		// UnassignedSpaceVisible 未分配业务线的 Bug 对同空间成员可见（PD 口径 2026-08-30）。
		// 只有在调用方**已确认 SpaceID 落在用户授权空间内**时才允许置 true——
		// req.SpaceId 是请求带上来的，不能直接当授权凭据。
		UnassignedSpaceVisible bool
		// UpdatedAtFrom/UpdatedAtTo Unix 秒，0=不限制
		UpdatedAtFrom int64
		UpdatedAtTo   int64
		// CreatedAtFrom/CreatedAtTo Unix 秒，0=不限制
		CreatedAtFrom int64
		CreatedAtTo   int64
	}

	BugsSummary struct {
		Total       int64
		Unresolved  int64
		Critical    int64
		Closed      int64
		MyCompleted int64
	}

	customBugsModel struct {
		*defaultBugsModel
	}
)

func NewBugsModel(conn sqlx.SqlConn) BugsModel {
	return &customBugsModel{
		defaultBugsModel: newBugsModel(conn),
	}
}

func (m *customBugsModel) withSession(session sqlx.Session) BugsModel {
	return NewBugsModel(sqlx.NewSqlConnFromSession(session))
}

// BugPrimaryBusinessInSpaceSQL matches a legacy Bug's primary business against an active
// space mapping. Arguments are SQL column expressions or bind placeholders, never values.
func BugPrimaryBusinessInSpaceSQL(businessExpr, spaceExpr string) string {
	return fmt.Sprintf(`exists (
		select 1 from space_business sb
		where sb.business_id::text = %s and sb.space_id::text = %s and sb.deleted_at is null
	)`, businessExpr, spaceExpr)
}

func (m *customBugsModel) FindByIDs(ctx context.Context, ids []string) ([]*Bugs, error) {
	if len(ids) == 0 {
		return []*Bugs{}, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where id in (%s) and deleted_at is null order by created_at desc",
		bugsRows, m.table, strings.Join(placeholders, ","))

	var rows []*Bugs
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customBugsModel) Insert(ctx context.Context, data *Bugs) (sql.Result, error) {
	// 重写 Insert，确保列数和占位符匹配（包含 id，排除 created_at/updated_at）
	query := fmt.Sprintf(
		`insert into %s (id, bug_no, bug_seq, title, description, severity, bug_type, client_type,
			discovery_method, discovery_phase, reproducible, auto_source, expected_result, actual_result,
			status, resolution, requirement_id, project_id, primary_business_id, watchers,
			discoverer_id, assignee_user_id, created_by, updated_by, deleted_at, iteration_id, note,
			space_id, retrospective)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29)`,
		m.table,
	)
	return m.conn.ExecCtx(ctx, query,
		data.Id, data.BugNo, data.BugSeq, data.Title, data.Description,
		data.Severity, data.BugType, data.ClientType, data.DiscoveryMethod, data.DiscoveryPhase,
		data.Reproducible, data.AutoSource, data.ExpectedResult, data.ActualResult,
		data.Status, data.Resolution, data.RequirementId, data.ProjectId, data.PrimaryBusinessId,
		data.Watchers, data.DiscovererId, data.AssigneeUserId,
		data.CreatedBy, data.UpdatedBy, data.DeletedAt, data.IterationId, data.Note,
		data.SpaceId, data.Retrospective,
	)
}

func (m *customBugsModel) Update(ctx context.Context, data *Bugs) error {
	// 重写 Update，确保列数和占位符匹配
	query := fmt.Sprintf(
		`update %s set
			bug_no=$2, bug_seq=$3, title=$4, description=$5, severity=$6, bug_type=$7,
			client_type=$8, discovery_method=$9, discovery_phase=$10, reproducible=$11,
			auto_source=$12, expected_result=$13, actual_result=$14, status=$15,
			resolution=$16, requirement_id=$17, project_id=$18, primary_business_id=$19,
			watchers=$20, discoverer_id=$21, assignee_user_id=$22,
			updated_by=$23, resolved_at=$24, closed_at=$25, updated_at=$26, deleted_at=$27,
			iteration_id=$28, note=$29, space_id=$30, retrospective=$31
		where id = $1`,
		m.table,
	)
	_, err := m.conn.ExecCtx(ctx, query,
		data.Id, data.BugNo, data.BugSeq, data.Title, data.Description,
		data.Severity, data.BugType, data.ClientType, data.DiscoveryMethod, data.DiscoveryPhase,
		data.Reproducible, data.AutoSource, data.ExpectedResult, data.ActualResult,
		data.Status, data.Resolution, data.RequirementId, data.ProjectId, data.PrimaryBusinessId,
		data.Watchers, data.DiscovererId, data.AssigneeUserId,
		data.UpdatedBy, data.ResolvedAt, data.ClosedAt, data.UpdatedAt, data.DeletedAt,
		data.IterationId, data.Note, data.SpaceId, data.Retrospective,
	)
	return err
}

func (m *customBugsModel) buildWhere(filter BugsFilter) (string, []any, bool) {
	var conditions []string
	var args []any
	idx := 1
	needBusinessJoin := false

	conditions = append(conditions, "b.deleted_at is null")

	// 空间归属过滤。两套语义由 SpaceFilterEnabled 切换，互不干扰。
	//
	// 旧语义（开关关闭，默认）：空间没有自己的字段可查，只能反推——
	// "这条 Bug 的业务线是否属于该空间"。业务线与空间是多对多，一条业务线挂 N 个空间，
	// 挂它下面的 Bug 就在 N 个空间都可见，一期 P0 的跨空间泄漏即源于此。
	//
	// 新语义（开关打开，F9）：space_id 优先，NULL 回退。
	//   (b.space_id = 当前空间)  OR  (b.space_id IS NULL AND 旧的业务线条件)
	// 左边管新数据：写入时就定好归属，判定精确，不再受业务线挂几个空间影响；
	// 右边管存量：还没回填 space_id 的老数据，可见性与改造前完全一致，
	// 避免"回填不全就集体失踪"。回填（F10）推进到哪，左边就自然覆盖到哪，
	// 不需要再改代码。
	//
	// 特别注意"空间无业务线"这个分支：旧语义直接 1=0 返回空——因为没有业务线就无从反推。
	// 新语义下这是必须支持的正常场景（F11 放开业务线必填后，业务线为空的 Bug 只能靠
	// space_id 找到）。此时左边的 b.space_id = 当前空间依然成立，不能再一刀切成空结果。
	if filter.SpaceFilterEnabled && strings.TrimSpace(filter.SpaceID) != "" {
		legacy := "1 = 0" // 无业务线可反推时，右边这半不匹配任何存量行
		if len(filter.SpaceBusinessIDs) > 0 {
			needBusinessJoin = true
			legacy = fmt.Sprintf(
				"(b.primary_business_id = ANY($%d) OR bb.business_id = ANY($%d) OR EXISTS (SELECT 1 FROM requirements r LEFT JOIN requirement_business rb ON r.id = rb.requirement_id WHERE r.id = b.requirement_id AND r.deleted_at IS NULL AND (r.business_id = ANY($%d) OR rb.business_id = ANY($%d))))",
				idx, idx, idx, idx)
			args = append(args, filter.SpaceBusinessIDs)
			idx++
		}
		conditions = append(conditions, fmt.Sprintf(
			"(b.space_id = $%d OR (b.space_id IS NULL AND %s))", idx, legacy))
		args = append(args, filter.SpaceID)
		idx++
	} else if filter.SpaceBusinessIDs != nil {
		// 旧语义，保持原样，逐字未改。
		if len(filter.SpaceBusinessIDs) > 0 {
			needBusinessJoin = true
			conditions = append(conditions, fmt.Sprintf(
				"(b.primary_business_id = ANY($%d) OR bb.business_id = ANY($%d) OR EXISTS (SELECT 1 FROM requirements r LEFT JOIN requirement_business rb ON r.id = rb.requirement_id WHERE r.id = b.requirement_id AND r.deleted_at IS NULL AND (r.business_id = ANY($%d) OR rb.business_id = ANY($%d))))",
				idx, idx, idx, idx))
			args = append(args, filter.SpaceBusinessIDs)
			idx++
		} else {
			conditions = append(conditions, "1 = 0") // 空间无业务线 → 返回空
		}
	}

	add := func(cond string, val any) {
		conditions = append(conditions, fmt.Sprintf("%s = $%d", cond, idx))
		args = append(args, val)
		idx++
	}

	if filter.ProjectId != "" {
		add("b.project_id", filter.ProjectId)
	}
	if filter.RequirementId != "" {
		add("b.requirement_id", filter.RequirementId)
	}
	if filter.Status != "" {
		statuses := strings.Split(filter.Status, ",")
		if len(statuses) > 1 {
			placeholders := make([]string, len(statuses))
			for i, s := range statuses {
				placeholders[i] = fmt.Sprintf("$%d", idx)
				args = append(args, strings.TrimSpace(s))
				idx++
			}
			conditions = append(conditions, fmt.Sprintf("b.status in (%s)", strings.Join(placeholders, ",")))
		} else {
			add("b.status", filter.Status)
		}
	}
	if filter.Severity != "" {
		severities := strings.Split(filter.Severity, ",")
		if len(severities) > 1 {
			placeholders := make([]string, len(severities))
			for i, s := range severities {
				placeholders[i] = fmt.Sprintf("$%d", idx)
				args = append(args, strings.TrimSpace(s))
				idx++
			}
			conditions = append(conditions, fmt.Sprintf("b.severity in (%s)", strings.Join(placeholders, ",")))
		} else {
			add("b.severity", filter.Severity)
		}
	}
	if filter.BugType != "" {
		add("b.bug_type", filter.BugType)
	}
	if filter.ClientType != "" {
		add("b.client_type", filter.ClientType)
	}
	if filter.DiscoveryMethod != "" {
		add("b.discovery_method", filter.DiscoveryMethod)
	}
	if filter.DiscoveryPhase != "" {
		add("b.discovery_phase", filter.DiscoveryPhase)
	}
	if filter.PrimaryBusinessId != "" {
		add("b.primary_business_id", filter.PrimaryBusinessId)
	}
	if filter.AssigneeId != "" {
		add("b.assignee_user_id", filter.AssigneeId)
	}
	if filter.DiscovererId != "" {
		add("b.discoverer_id", filter.DiscovererId)
	}
	if filter.CreatedById != "" {
		add("b.created_by", filter.CreatedById)
	}
	keyword := filter.Keyword
	if filter.ResolveQuery != "" {
		keyword = filter.ResolveQuery
	}
	if keyword != "" {
		conditions = append(conditions, fmt.Sprintf("(b.id::text ILIKE $%d ESCAPE '~' OR b.title ILIKE $%d ESCAPE '~' OR b.bug_no ILIKE $%d ESCAPE '~')", idx, idx, idx))
		args = append(args, "%"+escapeILIKEPrefix(keyword)+"%")
		idx++
	}
	if filter.NotInStatus != "" {
		statuses := strings.Split(filter.NotInStatus, ",")
		placeholders := make([]string, len(statuses))
		for i, s := range statuses {
			placeholders[i] = fmt.Sprintf("$%d", idx)
			args = append(args, strings.TrimSpace(s))
			idx++
		}
		conditions = append(conditions, fmt.Sprintf("b.status not in (%s)", strings.Join(placeholders, ",")))
	}
	if filter.Note != "" {
		conditions = append(conditions, fmt.Sprintf("b.note ILIKE $%d ESCAPE '~'", idx))
		args = append(args, "%"+escapeILIKEPrefix(filter.Note)+"%")
		idx++
	}
	if filter.UpdatedAtFrom != 0 {
		conditions = append(conditions, fmt.Sprintf("extract(epoch from b.updated_at) >= $%d", idx))
		args = append(args, filter.UpdatedAtFrom)
		idx++
	}
	if filter.UpdatedAtTo != 0 {
		conditions = append(conditions, fmt.Sprintf("extract(epoch from b.updated_at) <= $%d", idx))
		args = append(args, filter.UpdatedAtTo)
		idx++
	}
	if filter.CreatedAtFrom != 0 {
		conditions = append(conditions, fmt.Sprintf("extract(epoch from b.created_at) >= $%d", idx))
		args = append(args, filter.CreatedAtFrom)
		idx++
	}
	if filter.CreatedAtTo != 0 {
		conditions = append(conditions, fmt.Sprintf("extract(epoch from b.created_at) <= $%d", idx))
		args = append(args, filter.CreatedAtTo)
		idx++
	}

	// 统一权限过滤（OR 并集）：业务线权限 OR 我是经办人 OR 我是创建人 OR 我是关注人
	var permParts []string

	// 1) 业务线权限：主导 OR 协作 OR 关联需求的业务线
	if filter.BusinessIDs != nil {
		if len(filter.BusinessIDs) > 0 {
			needBusinessJoin = true
			permParts = append(permParts, fmt.Sprintf(
				"(b.primary_business_id = ANY($%d) OR bb.business_id = ANY($%d) OR EXISTS (SELECT 1 FROM requirements r LEFT JOIN requirement_business rb ON r.id = rb.requirement_id WHERE r.id = b.requirement_id AND r.deleted_at IS NULL AND (r.business_id = ANY($%d) OR rb.business_id = ANY($%d))))",
				idx, idx, idx, idx))
			args = append(args, filter.BusinessIDs)
			idx++
		}
		// len==0 时不添加子条件，留给 mine/watcher 兜底
	}

	// 2) 我是经办人（含 bug_work_items 关联的经办人）/ 3) 我是发现人 / 4) 我是创建人 / 5) 我是关注人
	if filter.CurrentUserID != "" {
		permParts = append(permParts, fmt.Sprintf("(b.assignee_user_id = $%d OR EXISTS (SELECT 1 FROM bug_work_items bw JOIN work_items wi ON wi.id = bw.work_item_id AND wi.deleted_at IS NULL WHERE bw.bug_id = b.id AND wi.assignee_user_id = $%d))", idx, idx+1))
		args = append(args, filter.CurrentUserID, filter.CurrentUserID)
		idx += 2

		permParts = append(permParts, fmt.Sprintf("b.discoverer_id = $%d", idx))
		args = append(args, filter.CurrentUserID)
		idx++

		permParts = append(permParts, fmt.Sprintf("b.created_by = $%d", idx))
		args = append(args, filter.CurrentUserID)
		idx++

		permParts = append(permParts, fmt.Sprintf("b.watchers @> to_jsonb($%d::text)", idx))
		args = append(args, filter.CurrentUserID)
		idx++
	}

	// 6) 未分配业务线的 Bug：同空间成员可见（PD 口径 2026-08-30）。
	//
	// 为什么这不算"越过业务线边界"：没有业务线的 Bug 本来就不属于任何业务线的管辖范围，
	// 不存在可被越过的团队边界。既有规矩「同空间跨业务线不得互看」保护的是**已归属**的数据。
	//
	// 不做的代价更大：PD 口径是"只给标题描述就建单"，无业务线会是常态而非例外；
	// 若只有创建人可见，组长/PM 在列表里看不到 → 没人 triage、没人补业务线 → Bug 事实上丢了。
	//
	// 边界仍然守得住：绑死 SpaceID，跨空间一条都看不到。
	// 严格限定「完全没有业务线归属」：主业务线为空 且 无协作业务线。
	// 注意：调用方必须先确认 SpaceID 在用户授权空间内才置 UnassignedSpaceVisible。
	if filter.UnassignedSpaceVisible && strings.TrimSpace(filter.SpaceID) != "" {
		permParts = append(permParts, fmt.Sprintf(
			"(COALESCE(b.primary_business_id, '') = '' AND NOT EXISTS ("+
				"SELECT 1 FROM bug_business bb_unassigned WHERE bb_unassigned.bug_id = b.id"+
				") AND b.space_id = $%d)", idx))
		args = append(args, filter.SpaceID)
		idx++
	}

	if len(permParts) > 0 {
		conditions = append(conditions, "("+strings.Join(permParts, " OR ")+")")
	} else if filter.BusinessIDs != nil && len(filter.BusinessIDs) == 0 {
		// 权限范围为空且无 user context → 返回空
		conditions = append(conditions, "1 = 0")
	}

	return "where " + strings.Join(conditions, " and "), args, needBusinessJoin
}

func (m *customBugsModel) buildOrderBy(filter BugsFilter) string {
	allowed := map[string]string{
		"bug_seq":    "b.bug_seq",
		"created_at": "b.created_at",
		"updated_at": "b.updated_at",
		"severity":   "b.severity",
		"status":     "b.status",
		"title":      "b.title",
	}
	column := "b.updated_at"
	if mapped, ok := allowed[strings.ToLower(filter.SortBy)]; ok {
		column = mapped
	}
	dir := "desc"
	if strings.ToUpper(filter.SortOrder) == "ASC" {
		dir = "asc"
	}
	if filter.StableOrder {
		return fmt.Sprintf("order by %s %s, b.id %s", column, dir, dir)
	}
	return fmt.Sprintf("order by %s %s", column, dir)
}

func (m *customBugsModel) FindList(ctx context.Context, filter BugsFilter, offset, limit int) ([]*Bugs, int64, error) {
	where, args, needBusinessJoin := m.buildWhere(filter)
	orderBy := m.buildOrderBy(filter)
	queryArgs := args
	if filter.ResolveQuery != "" {
		argument := len(args) + 1
		orderBy = fmt.Sprintf("order by case when lower(b.id::text) = lower($%d) then 3 when lower(b.bug_no) = lower($%d) or lower(b.title) = lower($%d) then 2 else 1 end desc, lower(b.title) asc, b.id asc", argument, argument, argument)
		queryArgs = append(append([]any(nil), args...), filter.ResolveQuery)
	}

	args = bugReadSQLArgs(ctx, args)
	queryArgs = bugReadSQLArgs(ctx, queryArgs)

	// 给所有列名加上 b. 前缀，避免 JOIN 时列引用歧义
	selectCols := "b." + strings.ReplaceAll(bugsRows, ",", ",b.")

	var total int64
	if needBusinessJoin {
		joinClause := fmt.Sprintf("%s b LEFT JOIN bug_business bb ON b.id = bb.bug_id", m.table)
		countQuery := fmt.Sprintf("select count(DISTINCT b.id) from %s %s", joinClause, where)
		if err := m.conn.QueryRowCtx(ctx, &total, countQuery, args...); err != nil {
			return nil, 0, err
		}
		query := fmt.Sprintf("select DISTINCT %s from %s %s %s limit %d offset %d",
			selectCols, joinClause, where, orderBy, limit, offset)
		if filter.ResolveQuery != "" {
			query = fmt.Sprintf("select %s from (select DISTINCT %s from %s %s) b %s limit %d offset %d",
				selectCols, selectCols, joinClause, where, orderBy, limit, offset)
		}
		var rows []*Bugs
		if err := m.conn.QueryRowsCtx(ctx, &rows, query, queryArgs...); err != nil {
			return nil, 0, err
		}
		return rows, total, nil
	}

	countQuery := fmt.Sprintf("select count(*) from %s b %s", m.table, where)
	if err := m.conn.QueryRowCtx(ctx, &total, countQuery, args...); err != nil {
		return nil, 0, err
	}

	query := fmt.Sprintf("select %s from %s b %s %s limit %d offset %d",
		selectCols, m.table, where, orderBy, limit, offset)

	var rows []*Bugs
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, queryArgs...); err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// BugsGroupCount 是 CountGrouped 的一格：状态 × 严重级别 → 条数。
type BugsGroupCount struct {
	Status   string `db:"status"`
	Severity string `db:"severity"`
	Count    int64  `db:"count"`
}

// CountGrouped 与 FindList 同一份 where，按 状态 × 严重级别 分组计数（REQ-3774 G-2 R8）。
//
// 本工具不分页：不走这条路就得把命中的全部行拉回内存再自己数——2026-09-11 test 实测
// 「我创建的 Bug」命中 891 条，只为回答"按严重级别分布"就要传回 891 条完整记录。
// 业务线 JOIN 的分支沿用 FindList 的 DISTINCT 口径，保证 summary 的 total
// 与列表模式的 total 逐条对得上。
func (m *customBugsModel) CountGrouped(ctx context.Context, filter BugsFilter) ([]BugsGroupCount, error) {
	query, args := m.buildCountGroupedQuery(filter)
	args = bugReadSQLArgs(ctx, args)
	var rows []BugsGroupCount
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

// buildCountGroupedQuery 与 buildWhere 一样是纯拼接，单独拆出来是为了能直接断言 SQL 形状——
// 业务线过滤会往参数里放 []string，sqlmock 的驱动转不了这个类型，走不了端到端的 mock 查询。
func (m *customBugsModel) buildCountGroupedQuery(filter BugsFilter) (string, []any) {
	where, args, needBusinessJoin := m.buildWhere(filter)
	countExpr := "count(*)"
	from := fmt.Sprintf("%s b", m.table)
	if needBusinessJoin {
		countExpr = "count(DISTINCT b.id)"
		from = fmt.Sprintf("%s b LEFT JOIN bug_business bb ON b.id = bb.bug_id", m.table)
	}
	return fmt.Sprintf("select b.status as status, b.severity as severity, %s as count from %s %s group by b.status, b.severity",
		countExpr, from, where), args
}

func (m *customBugsModel) Summary(ctx context.Context, filter BugsFilter, currentUserID string) (*BugsSummary, error) {
	where, args, needBusinessJoin := m.buildWhere(filter)

	var total, unresolved, critical, closed, myCompleted int64

	makeQuery := func(extraConds string) string {
		if needBusinessJoin {
			return fmt.Sprintf("select count(DISTINCT b.id) from %s b LEFT JOIN bug_business bb ON b.id = bb.bug_id %s%s",
				m.table, where, extraConds)
		}
		return fmt.Sprintf("select count(*) from %s b %s%s", m.table, where, extraConds)
	}

	if err := m.conn.QueryRowCtx(ctx, &total, makeQuery(""), args...); err != nil {
		return nil, err
	}
	if err := m.conn.QueryRowCtx(ctx, &unresolved, makeQuery(" and b.status not in ('closed', 'suspended')"), args...); err != nil {
		return nil, err
	}
	if err := m.conn.QueryRowCtx(ctx, &critical, makeQuery(" and b.severity in ('blocker', 'critical') and b.status != 'closed'"), args...); err != nil {
		return nil, err
	}
	if err := m.conn.QueryRowCtx(ctx, &closed, makeQuery(" and b.status = 'closed'"), args...); err != nil {
		return nil, err
	}

	// 我的已完成：在统一权限块基础上加 status='closed'
	if err := m.conn.QueryRowCtx(ctx, &myCompleted, makeQuery(" and b.status = 'closed'"), args...); err != nil {
		return nil, err
	}

	return &BugsSummary{
		Total:       total,
		Unresolved:  unresolved,
		Critical:    critical,
		Closed:      closed,
		MyCompleted: myCompleted,
	}, nil
}

func (m *customBugsModel) FindByRequirementID(ctx context.Context, requirementID string) ([]*Bugs, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return []*Bugs{}, nil
	}
	query := fmt.Sprintf("select %s from %s where requirement_id = $1 and deleted_at is null order by created_at desc",
		bugsRows, m.table)
	var rows []*Bugs
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, requirementID); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customBugsModel) SoftDelete(ctx context.Context, id string) error {
	query := fmt.Sprintf("update %s set deleted_at = now(), updated_at = now() where id = $1 and deleted_at is null", m.table)
	_, err := m.conn.ExecCtx(ctx, query, id)
	return err
}
