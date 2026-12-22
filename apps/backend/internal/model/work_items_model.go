package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ WorkItemsModel = (*customWorkItemsModel)(nil)

type (
	// WorkItemsModel is an interface to be customized, add more methods here,
	// and implement the added methods in customWorkItemsModel.
	WorkItemsModel interface {
		workItemsModel
		withSession(session sqlx.Session) WorkItemsModel
		FindList(ctx context.Context, filter WorkItemsFilter, offset, limit int) ([]*WorkItems, error)
		Count(ctx context.Context, filter WorkItemsFilter) (int64, error)
		CountGrouped(ctx context.Context, filter WorkItemsFilter) ([]WorkItemsGroupCount, error)
		CountIncompleteByNode(ctx context.Context, nodeID string) (int64, error)
		FindByNodeAndAssignee(ctx context.Context, nodeID, assigneeUserID string) (*WorkItems, error)
		FindReviewBySource(ctx context.Context, sourceWorkItemID string) (*WorkItems, error)
		FindIDsByRequirementID(ctx context.Context, requirementID string) ([]string, error)
		FindByRequirementIDs(ctx context.Context, requirementIDs []string) ([]*WorkItems, error)
		FindByIDs(ctx context.Context, ids []string) ([]*WorkItems, error)
		UpdateRuntimeFields(ctx context.Context, data *WorkItems) error
		SoftDelete(ctx context.Context, id string) error
	}

	WorkItemsFilter struct {
		RequirementID       string
		RequirementIDs      []string
		RequirementNodeID   string
		WorkItemType        string
		ExcludeWorkItemType string
		AssigneeUserID      string
		Status              string
		Title               string // 模糊搜索
		AgentPriority       string // Agent 工作项自身优先级（extra.agent_fields.priority）
		AgentKeyword        string // Agent 标题/描述模糊搜索
		AgentPrioritySort   bool   // 仅 Agent 查询按工作项自身优先级排序
		ResolveQuery        string // ID/编号(WI-)/title/status 解析查询，按匹配等级排序
		PlannedEndFrom      *time.Time
		PlannedEndTo        *time.Time
		IncompleteOnly      bool
		SortBy              string   // 排序字段
		SortOrder           string   // 排序方向: asc/desc
		ValidNodeRoleIDs    []string // 只返回节点 role_id 在此列表中的工作项（空则不过滤）
		WorkItemIds         []string // 指定 work_item ID 列表（用于 bug_id 等外部实体关联查询）
	}

	customWorkItemsModel struct {
		*defaultWorkItemsModel
	}
)

// NewWorkItemsModel returns a model for the database table.
func NewWorkItemsModel(conn sqlx.SqlConn) WorkItemsModel {
	return &customWorkItemsModel{
		defaultWorkItemsModel: newWorkItemsModel(conn),
	}
}

func (m *customWorkItemsModel) withSession(session sqlx.Session) WorkItemsModel {
	return NewWorkItemsModel(sqlx.NewSqlConnFromSession(session))
}

// Bug work items may have no requirement node. Nullable decoding is independent
// of authorization: callers retain their original user and visibility filters.
type workItemReadRow struct {
	WorkItems
	RequirementNodeID sql.NullString `db:"requirement_node_id"`
}

func (r *workItemReadRow) workItem() *WorkItems {
	r.WorkItems.RequirementNodeId = r.RequirementNodeID.String
	return &r.WorkItems
}

func (m *customWorkItemsModel) FindOne(ctx context.Context, id string) (*WorkItems, error) {
	query := fmt.Sprintf("select %s from %s where id = $1 limit 1", workItemsRows, m.table)
	var row workItemReadRow
	// The scan wrapper shadows one embedded field, so use tag-based partial
	// scanning rather than comparing the number of Go fields to SQL columns.
	if err := m.conn.QueryRowPartialCtx(ctx, &row, query, id); err != nil {
		if err == sqlx.ErrNotFound {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return row.workItem(), nil
}

func (m *customWorkItemsModel) FindByIDs(ctx context.Context, ids []string) ([]*WorkItems, error) {
	if len(ids) == 0 {
		return []*WorkItems{}, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf("select %s from %s where id in (%s) and deleted_at is null order by created_at desc",
		workItemsRows, m.table, strings.Join(placeholders, ","))

	var scanned []workItemReadRow
	if err := m.conn.QueryRowsPartialCtx(ctx, &scanned, query, args...); err != nil {
		return nil, err
	}
	var rows []*WorkItems
	for i := range scanned {
		rows = append(rows, scanned[i].workItem())
	}
	return rows, nil
}

func (m *customWorkItemsModel) buildWhere(filter WorkItemsFilter) (string, []any) {
	var conditions []string
	var args []any
	idx := 1

	conditions = append(conditions, "wi.deleted_at is null")
	// Requirement/review tasks remain as history after their parent is deleted.
	// Apply visibility before pagination and counting; standalone bug tasks remain visible.
	conditions = append(conditions, "(wi.work_item_type = 'bug' OR EXISTS (SELECT 1 FROM requirements owner_req WHERE owner_req.id::text = wi.requirement_id AND owner_req.deleted_at IS NULL))")

	if filter.RequirementID != "" {
		conditions = append(conditions, fmt.Sprintf("wi.requirement_id = $%d", idx))
		args = append(args, filter.RequirementID)
		idx++
	} else if len(filter.RequirementIDs) > 0 {
		conditions = append(conditions, fmt.Sprintf("wi.requirement_id = ANY($%d)", idx))
		args = append(args, filter.RequirementIDs)
		idx++
	}
	if filter.RequirementNodeID != "" {
		conditions = append(conditions, fmt.Sprintf("wi.requirement_node_id = $%d", idx))
		args = append(args, filter.RequirementNodeID)
		idx++
	}
	if filter.WorkItemType != "" {
		conditions = append(conditions, fmt.Sprintf("wi.work_item_type = $%d", idx))
		args = append(args, filter.WorkItemType)
		idx++
	}
	if filter.ExcludeWorkItemType != "" {
		conditions = append(conditions, fmt.Sprintf("wi.work_item_type <> $%d", idx))
		args = append(args, filter.ExcludeWorkItemType)
		idx++
	}
	if filter.AssigneeUserID != "" {
		conditions = append(conditions, fmt.Sprintf("wi.assignee_user_id = $%d", idx))
		args = append(args, filter.AssigneeUserID)
		idx++
	}
	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("wi.status = $%d", idx))
		args = append(args, filter.Status)
		idx++
	}
	if filter.Title != "" {
		conditions = append(conditions, fmt.Sprintf("wi.title ILIKE $%d", idx))
		args = append(args, "%"+filter.Title+"%")
		idx++
	}
	if filter.AgentPriority != "" {
		conditions = append(conditions, fmt.Sprintf("coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority) = $%d", idx))
		args = append(args, filter.AgentPriority)
		idx++
	}
	if filter.AgentKeyword != "" {
		conditions = append(conditions, fmt.Sprintf("(wi.title ILIKE $%d OR coalesce(nullif(wi.description, ''), wi.extra::jsonb #>> '{agent_fields,description}', '') ILIKE $%d)", idx, idx))
		args = append(args, "%"+filter.AgentKeyword+"%")
		idx++
	}
	if filter.ResolveQuery != "" {
		// work_item_no 必须在这里匹配：这条 WHERE 是**预筛闸门**，Go 侧的
		// agentWorkItemMatchTier 只是二次过滤。只改 Go 侧，行根本捞不回来，
		// 现象是"改了等于没改"（REQ-3774 收尾遗留缺陷的根因之一）。
		// ::text 是因为 work_item_no 允许为空，直接 ILIKE 对 NULL 不命中但不报错。
		conditions = append(conditions, fmt.Sprintf(
			"(wi.id::text ILIKE $%d ESCAPE '~' OR wi.title ILIKE $%d ESCAPE '~' OR wi.status ILIKE $%d ESCAPE '~' OR coalesce(wi.work_item_no, '') ILIKE $%d ESCAPE '~')",
			idx, idx, idx, idx))
		args = append(args, "%"+escapeILIKEPrefix(filter.ResolveQuery)+"%")
		idx++
	}
	if filter.PlannedEndFrom != nil {
		conditions = append(conditions, fmt.Sprintf("wi.planned_end_at >= $%d", idx))
		args = append(args, filter.PlannedEndFrom.UTC())
		idx++
	}
	if filter.PlannedEndTo != nil {
		conditions = append(conditions, fmt.Sprintf("wi.planned_end_at <= $%d", idx))
		args = append(args, filter.PlannedEndTo.UTC())
		idx++
	}
	if filter.IncompleteOnly {
		conditions = append(conditions, "wi.status not in ('completed', 'skipped')")
	}
	if len(filter.ValidNodeRoleIDs) > 0 {
		placeholders := make([]string, len(filter.ValidNodeRoleIDs))
		for i, roleID := range filter.ValidNodeRoleIDs {
			placeholders[i] = fmt.Sprintf("$%d", idx)
			args = append(args, roleID)
			idx++
		}
		conditions = append(conditions, fmt.Sprintf(`wi.requirement_node_id IN (SELECT id FROM requirement_nodes rn WHERE rn.role_id IN (%s) AND rn.deleted_at IS NULL)`, strings.Join(placeholders, ", ")))
	}
	if len(filter.WorkItemIds) > 0 {
		placeholders := make([]string, len(filter.WorkItemIds))
		for i, wid := range filter.WorkItemIds {
			placeholders[i] = fmt.Sprintf("$%d", idx)
			args = append(args, wid)
			idx++
		}
		conditions = append(conditions, fmt.Sprintf("wi.id in (%s)", strings.Join(placeholders, ", ")))
	}

	return "where " + strings.Join(conditions, " and "), args
}

// buildOrderBy 构建 ORDER BY 子句，使用白名单防止 SQL 注入
func (m *customWorkItemsModel) buildOrderBy(filter WorkItemsFilter) string {
	// 允许的排序字段白名单
	allowedColumns := map[string]string{
		"created_at":       "wi.created_at",
		"updated_at":       "wi.updated_at",
		"planned_start_at": "wi.planned_start_at",
		"planned_end_at":   "wi.planned_end_at",
		"status":           "wi.status",
		"priority":         "r.priority",
		"title":            "lower(wi.title)",
	}

	column := "wi.created_at" // 默认按创建时间
	if filter.SortBy != "" {
		if mapped, ok := allowedColumns[strings.ToLower(filter.SortBy)]; ok {
			column = mapped
		}
	}
	if filter.AgentPrioritySort && strings.EqualFold(filter.SortBy, "priority") {
		column = "coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority)"
	}

	direction := "desc" // 默认降序
	if filter.SortOrder != "" {
		if strings.ToLower(filter.SortOrder) == "asc" {
			direction = "asc"
		}
	}

	nulls := ""
	if column == "wi.planned_start_at" || column == "wi.planned_end_at" {
		if direction == "asc" {
			nulls = " nulls first"
		} else {
			nulls = " nulls last"
		}
	}
	return fmt.Sprintf("order by %s %s%s, wi.id %s", column, direction, nulls, direction)
}

func (m *customWorkItemsModel) FindList(ctx context.Context, filter WorkItemsFilter, offset, limit int) ([]*WorkItems, error) {
	where, args := m.buildWhere(filter)
	orderBy := m.buildOrderBy(filter)
	if filter.ResolveQuery != "" {
		argument := len(args) + 1
		orderBy = fmt.Sprintf("order by case when lower(wi.id::text) = lower($%d) then 3 when lower(wi.title) = lower($%d) then 2 else 1 end desc, lower(wi.title) asc, wi.id asc", argument, argument)
		args = append(args, filter.ResolveQuery)
	}
	joinClause := ""
	if strings.EqualFold(filter.SortBy, "priority") || filter.AgentPriority != "" {
		joinClause = "join requirements r on r.id::text = wi.requirement_id and r.deleted_at is null"
	}
	prefixedRows := prefixColumns(workItemsRows, "wi")
	query := fmt.Sprintf("select %s from %s wi %s %s %s limit %d offset %d",
		prefixedRows, m.table, joinClause, where, orderBy, limit, offset)

	var rows []*WorkItems
	err := m.conn.QueryRowsCtx(ctx, &rows, query, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// WorkItemsGroupCount 是 CountGrouped 的一格：状态 × 优先级 → 条数。
type WorkItemsGroupCount struct {
	Status   string `db:"status"`
	Priority string `db:"priority"`
	Count    int64  `db:"count"`
}

// CountGrouped 与 Count 同一份 where，按 状态 × 优先级 分组计数（REQ-3774 G-2 R8）。
// 优先级取 Agent 字段优先、退回需求优先级，与 AgentPriority 过滤和排序的口径一致。
//
// join 必须写 r.id::text：requirements.id 是 uuid，work_items.requirement_id 是 varchar，
// 直接比会报 "operator does not exist: uuid = character varying"。
// 2026-09-11 test 实测：本文件另外两处 priority join 一直少这个强转，
// work_item.search 带 requirement_id/node_id 再加 priority 过滤或排序就必炸（既有缺陷，一并修）。
func (m *customWorkItemsModel) CountGrouped(ctx context.Context, filter WorkItemsFilter) ([]WorkItemsGroupCount, error) {
	where, args := m.buildWhere(filter)
	query := fmt.Sprintf(`select wi.status as status,
		coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority, '') as priority,
		count(*) as count
		from %s wi join requirements r on r.id::text = wi.requirement_id and r.deleted_at is null %s
		group by wi.status, coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority, '')`, m.table, where)
	var rows []WorkItemsGroupCount
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customWorkItemsModel) Count(ctx context.Context, filter WorkItemsFilter) (int64, error) {
	where, args := m.buildWhere(filter)
	joinClause := ""
	if strings.EqualFold(filter.SortBy, "priority") || filter.AgentPriority != "" {
		joinClause = "join requirements r on r.id::text = wi.requirement_id and r.deleted_at is null"
	}
	query := fmt.Sprintf("select count(*) from %s wi %s %s", m.table, joinClause, where)

	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, args...)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customWorkItemsModel) CountIncompleteByNode(ctx context.Context, nodeID string) (int64, error) {
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" {
		return 0, nil
	}
	query := fmt.Sprintf("select count(*) from %s wi where wi.requirement_node_id = $1 and wi.deleted_at is null and wi.work_item_type <> 'review' and wi.status <> 'completed'", m.table)
	var count int64
	err := m.conn.QueryRowCtx(ctx, &count, query, nodeID)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (m *customWorkItemsModel) UpdateRuntimeFields(ctx context.Context, data *WorkItems) error {
	query := fmt.Sprintf(`update %s set title = $2, description = $3, assignee_user_id = $4, status = $5, release_tag = $6, planned_start_at = $7, planned_end_at = $8, estimate_days = $9, started_at = $10, completed_at = $11, extra = $12, updated_at = $13, updated_by = $14, review_result = $15 where id = $1 and deleted_at is null`, m.table)
	_, err := m.conn.ExecCtx(ctx, query,
		data.Id,
		data.Title,
		data.Description,
		data.AssigneeUserId,
		data.Status,
		data.ReleaseTag,
		data.PlannedStartAt,
		data.PlannedEndAt,
		data.EstimateDays,
		data.StartedAt,
		data.CompletedAt,
		data.Extra,
		data.UpdatedAt,
		data.UpdatedBy,
		data.ReviewResult,
	)
	return err
}

func (m *customWorkItemsModel) FindByNodeAndAssignee(ctx context.Context, nodeID, assigneeUserID string) (*WorkItems, error) {
	query := fmt.Sprintf("select %s from %s where requirement_node_id = $1 and assignee_user_id = $2 and work_item_type <> 'review' and deleted_at is null limit 1",
		workItemsRows, m.table)
	var resp WorkItems
	err := m.conn.QueryRowCtx(ctx, &resp, query, nodeID, assigneeUserID)
	switch err {
	case nil:
		return &resp, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customWorkItemsModel) FindReviewBySource(ctx context.Context, sourceWorkItemID string) (*WorkItems, error) {
	query := fmt.Sprintf("select %s from %s where source_work_item_id = $1 and work_item_type = 'review' and deleted_at is null and extra #>> '{review,reviewType}' = 'REQUIREMENT_QUALITY_REVIEW' limit 1", workItemsRows, m.table)
	var resp WorkItems
	err := m.conn.QueryRowCtx(ctx, &resp, query, sourceWorkItemID)
	switch err {
	case nil:
		return &resp, nil
	case sqlx.ErrNotFound:
		return nil, ErrNotFound
	default:
		return nil, err
	}
}

func (m *customWorkItemsModel) FindIDsByRequirementID(ctx context.Context, requirementID string) ([]string, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return []string{}, nil
	}
	query := fmt.Sprintf(`select id from %s wi
		where wi.requirement_id = $1 and wi.deleted_at is null
		order by wi.created_at asc`, m.table)
	var rows []struct {
		Id string `db:"id"`
	}
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, requirementID); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if id := strings.TrimSpace(row.Id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (m *customWorkItemsModel) FindByRequirementIDs(ctx context.Context, requirementIDs []string) ([]*WorkItems, error) {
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
		return []*WorkItems{}, nil
	}

	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for i, id := range ids {
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
		args = append(args, id)
	}
	query := fmt.Sprintf(
		"select %s from %s where requirement_id in (%s) and deleted_at is null order by requirement_id asc, created_at asc",
		workItemsRows, m.table, strings.Join(placeholders, ","),
	)
	var rows []*WorkItems
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *customWorkItemsModel) SoftDelete(ctx context.Context, id string) error {
	query := fmt.Sprintf("update %s set deleted_at = now(), updated_at = now() where id = $1 and deleted_at is null", m.table)
	_, err := m.conn.ExecCtx(ctx, query, id)
	return err
}
