package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// DefaultRequirementPriority applies only when creating a requirement without an explicit priority.
const DefaultRequirementPriority = "P2"

var _ RequirementsModel = (*customRequirementsModel)(nil)

type (
	// RequirementsModel is an interface to be customized, add more methods here,
	// and implement the added methods in customRequirementsModel.
	RequirementsModel interface {
		requirementsModel
		withSession(session sqlx.Session) RequirementsModel
		FindList(ctx context.Context, filter RequirementsFilter, offset, limit int) ([]*Requirements, error)
		Count(ctx context.Context, filter RequirementsFilter) (int64, error)
		FindOneForUpdate(ctx context.Context, id string) (*Requirements, error)
		UpdateInfoReviewSites(ctx context.Context, id string, sites []string) error
		UpdateInfoReviewFields(ctx context.Context, id string, requirementType, complexity *string, clientTypes *[]string) error
		// GetSpaceIDByRequirementID 通过需求 ID 查询空间 ID
		GetSpaceIDByRequirementID(ctx context.Context, requirementID string) (string, error)
		// GetSpaceIDsByRequirementIDs 批量通过需求 ID 查询空间 ID（需求 → 项目 → 空间）。
		GetSpaceIDsByRequirementIDs(ctx context.Context, requirementIDs []string) (map[string]string, error)
		// GetSpaceIDByCardID 通过卡片 ID 查询空间 ID
		GetSpaceIDByCardID(ctx context.Context, cardID string) (string, error)
		FindByIDs(ctx context.Context, ids []string) ([]*Requirements, error)
		FindRecentLeadBusinessIDByCreatorAndSpace(ctx context.Context, creatorID, spaceID string) (string, error)
		FindRecentRequirementSelectionByCreatorAndSpace(ctx context.Context, creatorID, spaceID string) (RecentRequirementSelection, error)
		// SyncReleasedDate 按给定发布节点 title 列表，汇总其下 work item 的计划结束日：
		// 写入 released_date，并按 release_tag 分别写入 fe/app/server_expected_release_date。
		SyncReleasedDate(ctx context.Context, requirementID string, releaseNodeTitles []string) error
		// SyncReleasedAt 在「需求发布」节点下全部 work item 均为 completed 时写入 released_at=now()。
		// transitionedToAllCompleted=true 表示本次操作使集合由未齐变为已齐（可刷新已有值）；
		// false 时仅在 released_at 为空时补写，避免已齐状态下重复 Patch 误刷。
		SyncReleasedAt(ctx context.Context, requirementID string, releaseNodeTitles []string, transitionedToAllCompleted bool) error
	}

	RequirementsFilter struct {
		RequirementID       string
		ProjectID           string
		AvailableForProject string
		SpaceID             string
		BusinessID          string
		BusinessIDs         []string // 新增：优先于单值 BusinessID，nil=不限制，空 slice=无业务线命中（可与 CurrentUserID 并集）
		// CurrentUserID 非空时，与 BusinessIDs 取并集：业务线 OR 我创建 OR 我参与/关注（requirement_participants，含 WATCHER）
		CurrentUserID    string
		Status           string
		Priority         string
		CurrentPhaseCode string
		ResolveQuery     string // ID/标题解析查询，按匹配等级排序
		SortByUpdatedAt  bool
	}

	customRequirementsModel struct {
		*defaultRequirementsModel
	}
)

// NewRequirementsModel returns a model for the database table.
func NewRequirementsModel(conn sqlx.SqlConn) RequirementsModel {
	return &customRequirementsModel{
		defaultRequirementsModel: newRequirementsModel(conn),
	}
}

func (m *customRequirementsModel) withSession(session sqlx.Session) RequirementsModel {
	return NewRequirementsModel(sqlx.NewSqlConnFromSession(session))
}

// Generated lookups include soft-deleted rows. Keep normal business reads (including
// MCP task callbacks and requirement-number resolution) aligned with list visibility.
func (m *customRequirementsModel) FindOne(ctx context.Context, id string) (*Requirements, error) {
	row, err := m.defaultRequirementsModel.FindOne(ctx, id)
	if err == nil && row.DeletedAt.Valid {
		return nil, ErrNotFound
	}
	return row, err
}

// Insert supplies the default even when a caller explicitly binds a zero-value string,
// which would otherwise bypass the database column DEFAULT.
func (m *customRequirementsModel) Insert(ctx context.Context, data *Requirements) (sql.Result, error) {
	data.Priority = strings.TrimSpace(data.Priority)
	if data.Priority == "" {
		data.Priority = DefaultRequirementPriority
	}
	return m.defaultRequirementsModel.Insert(ctx, data)
}

func (m *customRequirementsModel) FindOneByRequirementNo(ctx context.Context, requirementNo string) (*Requirements, error) {
	row, err := m.defaultRequirementsModel.FindOneByRequirementNo(ctx, requirementNo)
	if err == nil && row.DeletedAt.Valid {
		return nil, ErrNotFound
	}
	return row, err
}

// FindOneForUpdate loads an active requirement and holds a row lock for the current transaction.
func (m *customRequirementsModel) FindOneForUpdate(ctx context.Context, id string) (*Requirements, error) {
	query := fmt.Sprintf("select %s from %s where id = $1 and deleted_at is null for update", requirementsRows, m.table)
	var row Requirements
	err := m.conn.QueryRowCtx(ctx, &row, query, id)
	switch err {
	case nil:
		return &row, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customRequirementsModel) FindByIDs(ctx context.Context, ids []string) ([]*Requirements, error) {
	if len(ids) == 0 {
		return []*Requirements{}, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where id in (%s) and deleted_at is null order by created_at desc",
		requirementsRows, m.table, strings.Join(placeholders, ","))

	var rows []*Requirements
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

// Update 覆盖生成的 Update：生成版本的字段集合（requirementsRowsWithPlaceHolder）显式剔除了
// updated_at，导致需求状态流转（完成 / 回滚 / 改期等）时 updated_at 不会变化。
// 此处复用生成的列集合并显式追加 updated_at = now()，让所有 RequirementsModel.Update 调用都正确刷新更新时间。
func (m *customRequirementsModel) Update(ctx context.Context, data *Requirements) error {
	// PostgreSqlJoin 从 $2 起编号，预留 $1 给 where id。
	// A late save must never clear the deletion marker from a stale snapshot.
	query := fmt.Sprintf("update %s set %s, updated_at = now() where id = $1 and deleted_at is null", m.table, requirementsRowsWithPlaceHolder)
	result, err := m.conn.ExecCtx(ctx, query, data.Id, data.RequirementNo, data.ProjectId, data.PmUserId, data.ProposerUserId, data.Title, data.Description, data.Priority, data.Status, data.CurrentPhaseCode, data.CurrentVisibleNodeId, data.ExpectedReleaseAt, data.ReleasedDate, data.ReleasedAt, data.FeExpectedReleaseDate, data.AppExpectedReleaseDate, data.ServerExpectedReleaseDate, data.StartedAt, data.CompletedAt, data.TerminatedAt, data.CreatedBy, data.UpdatedBy, data.DeletedAt, data.Extra, data.TemplateId, data.TemplateNameSnapshot, data.TemplateVersionSnapshot, data.BusinessId, data.LeadBusinessId, data.IsUrgent, data.RequiresTranslation, data.RequirementType, data.SourceType, data.ProposedAt, data.ParentRequirementId, data.TerminateReason, data.IterationId, data.Summary)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}

// SyncReleasedDate 汇总指定 title 的发布节点下、未删除 requirement 类 work item 的
// planned_end_at 取 MAX 后写回：
// - released_date：全部任务 MAX
// - fe/app/server_expected_release_date：按 release_tag 分组后的 MAX
// 兼容前端把东八区日历日序列化为 YYYY-MM-DD / YYYY-MM-DDT…Z（含日末 23:59:59Z），
// 上述 date 列一律按 UTC 截日入库，避免按 Asia/Shanghai 截日导致 +1 天。
// 不在 work-item 入口改写 planned_end_at，仅在此处落 date 列时处理。
// 无可用结束日时对应字段置为 NULL。
//
// 使用节点 title（而非 phase_code）识别发布节点的原因：
// 不同需求模板的发布阶段 phase_code 不一致（如 Codriver 默认模板为 ACCEPTANCE，
// 其他模板可能为 RELEASE），无法用单一 phase_code 判定；经 PM 确认，以节点标题匹配为准。
func (m *customRequirementsModel) SyncReleasedDate(ctx context.Context, requirementID string, releaseNodeTitles []string) error {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}
	titles := make([]string, 0, len(releaseNodeTitles))
	for _, title := range releaseNodeTitles {
		title = strings.TrimSpace(title)
		if title != "" {
			titles = append(titles, title)
		}
	}
	if len(titles) == 0 {
		return nil
	}

	titlePlaceholders := make([]string, 0, len(titles))
	args := make([]any, 0, 1+len(titles))
	args = append(args, requirementID)
	for i, title := range titles {
		titlePlaceholders = append(titlePlaceholders, fmt.Sprintf("$%d", i+2))
		args = append(args, title)
	}

	query := fmt.Sprintf(`
UPDATE %s
SET released_date = agg.released_date,
    fe_expected_release_date = agg.fe_expected_release_date,
    app_expected_release_date = agg.app_expected_release_date,
    server_expected_release_date = agg.server_expected_release_date,
    updated_at = NOW()
FROM (
	SELECT
		MAX((wi.planned_end_at AT TIME ZONE 'UTC')::date) AS released_date,
		MAX((wi.planned_end_at AT TIME ZONE 'UTC')::date) FILTER (WHERE wi.release_tag = 'FE') AS fe_expected_release_date,
		MAX((wi.planned_end_at AT TIME ZONE 'UTC')::date) FILTER (WHERE wi.release_tag = 'APP') AS app_expected_release_date,
		MAX((wi.planned_end_at AT TIME ZONE 'UTC')::date) FILTER (WHERE wi.release_tag = 'SERVER') AS server_expected_release_date
	FROM public.work_items wi
	INNER JOIN public.requirement_nodes rn
		ON rn.id::text = wi.requirement_node_id
	   AND rn.deleted_at IS NULL
	   AND rn.title IN (%s)
	WHERE wi.requirement_id = $1
	  AND wi.deleted_at IS NULL
	  AND wi.work_item_type = 'requirement'
	  AND wi.planned_end_at IS NOT NULL
) agg
WHERE id::text = $1
  AND deleted_at IS NULL`, m.table, strings.Join(titlePlaceholders, ", "))
	_, err := m.conn.ExecCtx(ctx, query, args...)
	return err
}

type releaseWorkItemCount struct {
	Total      int64 `db:"total"`
	Incomplete int64 `db:"incomplete"`
}

// SyncReleasedAt 当指定 title 的发布节点下存在至少一条未删除 requirement 类 work item，
// 且全部为 completed 时，将 released_at 写为 now()。
// 未齐或不存在发布任务时不改动（不清空）。
// transitionedToAllCompleted=true 时允许覆盖已有 released_at；否则仅在 released_at IS NULL 时写入。
func (m *customRequirementsModel) SyncReleasedAt(ctx context.Context, requirementID string, releaseNodeTitles []string, transitionedToAllCompleted bool) error {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}
	titles := make([]string, 0, len(releaseNodeTitles))
	for _, title := range releaseNodeTitles {
		title = strings.TrimSpace(title)
		if title != "" {
			titles = append(titles, title)
		}
	}
	if len(titles) == 0 {
		return nil
	}

	titlePlaceholders := make([]string, 0, len(titles))
	countArgs := make([]any, 0, 1+len(titles))
	countArgs = append(countArgs, requirementID)
	for i, title := range titles {
		titlePlaceholders = append(titlePlaceholders, fmt.Sprintf("$%d", i+2))
		countArgs = append(countArgs, title)
	}
	titleIN := strings.Join(titlePlaceholders, ", ")

	var counts releaseWorkItemCount
	countQuery := fmt.Sprintf(`
		SELECT
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE lower(wi.status) <> 'completed') AS incomplete
		FROM public.work_items wi
		INNER JOIN public.requirement_nodes rn
			ON rn.id::text = wi.requirement_node_id
		   AND rn.deleted_at IS NULL
		   AND rn.title IN (%s)
		WHERE wi.requirement_id = $1
		  AND wi.deleted_at IS NULL
		  AND wi.work_item_type = 'requirement'`, titleIN)
	if err := m.conn.QueryRowCtx(ctx, &counts, countQuery, countArgs...); err != nil {
		return err
	}
	if counts.Total == 0 || counts.Incomplete > 0 {
		return nil
	}

	updateQuery := fmt.Sprintf(`
UPDATE %s
SET released_at = NOW(),
    updated_at = NOW()
WHERE id::text = $1
  AND deleted_at IS NULL
  AND ($2 OR released_at IS NULL)`, m.table)
	_, err := m.conn.ExecCtx(ctx, updateQuery, requirementID, transitionedToAllCompleted)
	return err
}

// buildWhere 构建 WHERE 子句。返回 (conditions, args, needBusinessJoin)。
// needBusinessJoin=true 表示需要 LEFT JOIN requirement_business 表。
func (m *customRequirementsModel) buildWhere(filter RequirementsFilter) (string, []any, bool) {
	var conditions []string
	var args []any
	idx := 1
	needBusinessJoin := false

	conditions = append(conditions, "r.deleted_at is null")

	if filter.RequirementID != "" {
		conditions = append(conditions, fmt.Sprintf("r.id = $%d", idx))
		args = append(args, filter.RequirementID)
		idx++
	}
	if filter.ProjectID != "" {
		conditions = append(conditions, fmt.Sprintf("r.project_id = $%d", idx))
		args = append(args, filter.ProjectID)
		idx++
	}
	if filter.AvailableForProject != "" {
		conditions = append(conditions, fmt.Sprintf("r.project_id != $%d", idx))
		args = append(args, filter.AvailableForProject)
		idx++
	}
	if filter.SpaceID != "" {
		conditions = append(conditions, fmt.Sprintf("r.project_id in (select id from projects where deleted_at is null and space_id = $%d)", idx))
		args = append(args, filter.SpaceID)
		idx++
	}
	// 权限可见范围：BusinessIDs 非 nil 时启用；与 CurrentUserID「我创建 / 我参与 / 我关注」取并集。
	if filter.BusinessIDs != nil {
		permParts := make([]string, 0, 3)
		if len(filter.BusinessIDs) > 0 {
			needBusinessJoin = true
			// 三个占位符复用同一个 idx（同一个 BusinessIDs 数组），所以下面的 args 仍然只追加一次。
			permParts = append(permParts, fmt.Sprintf("(r.business_id = ANY($%d) OR r.lead_business_id = ANY($%d) OR rb.business_id = ANY($%d))", idx, idx, idx))
			args = append(args, filter.BusinessIDs)
			idx++
		}
		if uid := strings.TrimSpace(filter.CurrentUserID); uid != "" {
			// 我创建
			permParts = append(permParts, fmt.Sprintf("r.created_by = $%d", idx))
			args = append(args, uid)
			idx++
			// 我参与 / 我关注：requirement_participants 含 PARTICIPANT、WATCHER 等成员类型
			permParts = append(permParts, fmt.Sprintf(`EXISTS (
				SELECT 1 FROM requirement_participants rp_auth
				WHERE rp_auth.requirement_id = r.id
					AND rp_auth.deleted_at IS NULL
					AND rp_auth.user_id = $%d
			)`, idx))
			args = append(args, uid)
			idx++
		}
		if len(permParts) > 0 {
			conditions = append(conditions, "("+strings.Join(permParts, " OR ")+")")
		} else {
			// BusinessIDs 为空且无当前用户 → 永假
			conditions = append(conditions, "1 = 0")
		}
	} else if filter.BusinessID != "" {
		// 降级：用单值（兼容旧逻辑）
		conditions = append(conditions, fmt.Sprintf("r.business_id = $%d", idx))
		args = append(args, filter.BusinessID)
		idx++
	}
	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("r.status = $%d", idx))
		args = append(args, filter.Status)
		idx++
	}
	if filter.Priority != "" {
		conditions = append(conditions, fmt.Sprintf("r.priority = $%d", idx))
		args = append(args, filter.Priority)
		idx++
	}
	if filter.CurrentPhaseCode != "" {
		conditions = append(conditions, fmt.Sprintf("r.current_phase_code = $%d", idx))
		args = append(args, filter.CurrentPhaseCode)
		idx++
	}
	if resolveQuery := strings.TrimSpace(filter.ResolveQuery); resolveQuery != "" {
		pattern := "%" + escapeILIKEPrefix(resolveQuery) + "%"
		conditions = append(conditions, fmt.Sprintf(`(
			r.title ILIKE $%d ESCAPE '~'
			OR lower(trim(r.id::text)) = lower(trim($%d))
			OR r.requirement_no ILIKE $%d ESCAPE '~'
		)`, idx, idx+1, idx+2))
		args = append(args, pattern, resolveQuery, pattern)
	}

	return "where " + strings.Join(conditions, " and "), args, needBusinessJoin
}

func (m *customRequirementsModel) FindList(ctx context.Context, filter RequirementsFilter, offset, limit int) ([]*Requirements, error) {
	where, args, needJoin := m.buildWhere(filter)
	joinClause := ""
	if needJoin {
		joinClause = "LEFT JOIN requirement_business rb ON r.id = rb.requirement_id"
	}
	// 仅在关联业务线时使用 DISTINCT 避免重复行；普通查询不需要去重。
	prefixedRows := prefixColumns(requirementsRows, "r")
	orderBy := "order by r.created_at desc"
	if filter.SortByUpdatedAt {
		orderBy = "order by r.updated_at desc, r.id desc"
	}
	queryArgs := args
	resolveQuery := strings.TrimSpace(filter.ResolveQuery)
	if resolveQuery != "" {
		if !filter.SortByUpdatedAt {
			idArg := len(args) - 2 // resolveQuery for ID exact match
			reqNoArg := len(args)  // pattern for requirement_no ILIKE
			orderBy = fmt.Sprintf("order by case when lower(trim(r.id::text)) = lower(trim($%d)) then 4 when r.requirement_no ILIKE $%d ESCAPE '~' then 3 when r.title ILIKE $%d ESCAPE '~' then 2 else 1 end desc, lower(r.title) asc, r.id asc", idArg, reqNoArg, reqNoArg)
		}
	}
	selectClause := "select"
	if needJoin {
		selectClause = "select distinct"
	}
	query := fmt.Sprintf("%s %s from %s r %s %s %s limit %d offset %d",
		selectClause, prefixedRows, m.table, joinClause, where, orderBy, limit, offset)
	if needJoin && resolveQuery != "" {
		query = fmt.Sprintf("select %s from (select distinct %s from %s r %s %s) r %s limit %d offset %d",
			prefixedRows, prefixedRows, m.table, joinClause, where, orderBy, limit, offset)
	}

	var rows []*Requirements
	err := m.conn.QueryRowsCtx(ctx, &rows, query, queryArgs...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customRequirementsModel) Count(ctx context.Context, filter RequirementsFilter) (int64, error) {
	where, args, needJoin := m.buildWhere(filter)
	joinClause := ""
	if needJoin {
		joinClause = "LEFT JOIN requirement_business rb ON r.id = rb.requirement_id"
	}
	query := fmt.Sprintf("select count(distinct r.id) from %s r %s %s", m.table, joinClause, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

// prefixColumns 给逗号分隔的列名添加表别名前缀。
func prefixColumns(cols, prefix string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		parts[i] = prefix + "." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

func (m *customRequirementsModel) GetSpaceIDByRequirementID(ctx context.Context, requirementID string) (string, error) {
	// 需求 -> 项目 -> 空间
	var spaceID string
	query := fmt.Sprintf(`
		select p.space_id 
		from %s r
		join projects p on r.project_id = p.id
		where r.id = $1 and r.deleted_at is null and p.deleted_at is null
	`, m.table)
	err := m.conn.QueryRowCtx(ctx, &spaceID, query, requirementID)
	if err != nil {
		return "", err
	}
	return spaceID, nil
}

// GetSpaceIDsByRequirementIDs 批量反查多个需求所属空间，避免 timeline 逐事件 N+1。
// 返回以需求 ID 为键、空间 ID 为值的映射；不存在或空间为空的需求不出现在结果中。
func (m *customRequirementsModel) GetSpaceIDsByRequirementIDs(ctx context.Context, requirementIDs []string) (map[string]string, error) {
	result := make(map[string]string, len(requirementIDs))
	ids := make([]string, 0, len(requirementIDs))
	seen := make(map[string]struct{}, len(requirementIDs))
	for _, id := range requirementIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return result, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf(`
		select r.id, p.space_id
		from %s r
		join projects p on r.project_id = p.id
		where r.id in (%s) and r.deleted_at is null and p.deleted_at is null
	`, m.table, strings.Join(placeholders, ","))
	var rows []struct {
		ID      string `db:"id"`
		SpaceID string `db:"space_id"`
	}
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if id := strings.TrimSpace(row.ID); id != "" {
			if spaceID := strings.TrimSpace(row.SpaceID); spaceID != "" {
				result[id] = spaceID
			}
		}
	}
	return result, nil
}

func (m *customRequirementsModel) GetSpaceIDByCardID(ctx context.Context, cardID string) (string, error) {
	// 卡片（requirement_nodes） -> 需求 -> 项目 -> 空间
	var spaceID string
	query := `
		select p.space_id
		from requirement_nodes rn
		join requirements r on rn.requirement_id = r.id
		join projects p on r.project_id = p.id
		where rn.id = $1 and rn.deleted_at is null and r.deleted_at is null and p.deleted_at is null
	`
	err := m.conn.QueryRowCtx(ctx, &spaceID, query, cardID)
	if err != nil {
		return "", err
	}
	return spaceID, nil
}

// UpdateInfoReviewSites saves only the new site field. General requirement
// updates keep their existing field behavior and do not write site snapshots.
func (m *customRequirementsModel) UpdateInfoReviewSites(ctx context.Context, id string, sites []string) error {
	query := fmt.Sprintf("update %s set info_review_sites = $2::text[], updated_at = now() where id = $1 and deleted_at is null", m.table)
	result, err := m.conn.ExecCtx(ctx, query, id, pq.Array(append([]string{}, sites...)))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	return nil
}
