package repo

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// WorkbenchRepository 工作台只读聚合查询仓库。
type WorkbenchRepository interface {
	Available() bool
	FindWorkItems(ctx context.Context, f WorkbenchFilter, sortSpec *WorkbenchSortSpec, page, pageSize int) ([]WorkbenchWorkItemRow, int64, error)
	Count(ctx context.Context, f WorkbenchFilter) (int64, error)
	FindDocsByWorkItems(ctx context.Context, ids []string) (map[string][]WorkbenchDocRow, error)
	FindLatestDocsByWorkItems(ctx context.Context, ids []string) (map[string][]WorkbenchDocRow, error)
	FindUserNamesByIDs(ctx context.Context, ids []string) (map[string]string, error)
}

type workbenchRepository struct {
	db *gorm.DB
}

func NewWorkbenchRepository(db *gorm.DB) WorkbenchRepository {
	if db == nil {
		return nil
	}
	return &workbenchRepository{db: db}
}

func (r *workbenchRepository) Available() bool {
	return r != nil && r.db != nil
}

// WorkbenchFilter 通用筛选。基础范围 = 排除 skipped。
type WorkbenchFilter struct {
	Conditions           []WorkbenchFilterCondition
	ConditionLogic       string
	FilterConditions     []WorkbenchFilterCondition
	FilterConditionLogic string
	TaskName             string
	Due                  *WorkbenchDueFilter
}

// WorkbenchFilterCondition 单条工作台筛选条件。
type WorkbenchFilterCondition struct {
	SpaceId      string
	WorkItemType string
	Field        string
	Op           string
	Values       []string
}

// WorkbenchDueFilter 到期日筛选（planned_end_at）。
type WorkbenchDueFilter struct {
	Op   string
	Date string
}

// WorkbenchSortSpec 排序。
type WorkbenchSortSpec struct {
	Field string
	Order string
}

type ordinalPair struct {
	key string
	ord int
}

var statusOrdinal = []ordinalPair{{"pending", 0}, {"in_progress", 1}, {"completed", 2}}
var bugStatusOrdinal = []ordinalPair{{"new", 0}, {"handling", 1}, {"resolved", 2}, {"closed", 3}, {"reopened", 4}, {"suspended", 5}}
var workbenchOpenBugStatuses = []string{"new", "handling", "resolved", "reopened", "suspended"}
var allBugStatuses = append(append([]string{}, workbenchOpenBugStatuses...), "closed")
var bugSeverityOrdinal = []ordinalPair{{"blocker", 0}, {"critical", 1}, {"major", 2}, {"minor", 3}, {"trivial", 4}}
var bugSeverityRawByLabel = map[string]string{
	"p0": "blocker",
	"p1": "critical",
	"p2": "major",
	"p3": "minor",
	"p4": "trivial",
}

const (
	effectiveStatusSQL    = "(CASE WHEN wi.work_item_type = 'bug' AND b.status = 'closed' THEN 'completed' ELSE wi.status END)"
	workbenchBusinessSQL  = "(CASE WHEN wi.work_item_type = 'bug' THEN b.primary_business_id::text ELSE NULL END)"
	workbenchSpaceIDSQL   = "(CASE WHEN wi.work_item_type = 'bug' THEN s.id::text ELSE rs.id::text END)"
	workbenchSpaceNameSQL = "(CASE WHEN wi.work_item_type = 'bug' THEN s.name ELSE rs.name END)"
)

// WorkbenchWorkItemRow work_items + requirement + assignee + node 的扁平查询结果。
type WorkbenchWorkItemRow struct {
	Id                   string     `gorm:"column:id"`
	Title                string     `gorm:"column:title"`
	WorkItemType         string     `gorm:"column:work_item_type"`
	Status               string     `gorm:"column:status"`
	AssigneeUserId       *string    `gorm:"column:assignee_user_id"`
	AssigneeName         *string    `gorm:"column:assignee_name"`
	PlannedStartAt       *time.Time `gorm:"column:planned_start_at"`
	PlannedEndAt         *time.Time `gorm:"column:planned_end_at"`
	EstimateDays         *string    `gorm:"column:estimate_days"`
	StartedAt            *time.Time `gorm:"column:started_at"`
	CompletedAt          *time.Time `gorm:"column:completed_at"`
	WorkItemUpdatedBy    string     `gorm:"column:work_item_updated_by"`
	RequirementId        string     `gorm:"column:requirement_id"`
	RequirementTitle     string     `gorm:"column:requirement_title"`
	RequirementPriority  string     `gorm:"column:requirement_priority"`
	BusinessId           *string    `gorm:"column:business_id"`
	SpaceId              *string    `gorm:"column:space_id"`
	SpaceName            *string    `gorm:"column:space_name"`
	NodeId               string     `gorm:"column:node_id"`
	NodeCode             string     `gorm:"column:node_code"`
	NodeTitle            *string    `gorm:"column:node_title"`
	BugId                *string    `gorm:"column:bug_id"`
	BugNo                *string    `gorm:"column:bug_no"`
	BugTitle             *string    `gorm:"column:bug_title"`
	BugStatus            *string    `gorm:"column:bug_status"`
	BugSeverity          *string    `gorm:"column:bug_severity"`
	BugType              *string    `gorm:"column:bug_type"`
	BugClientType        *string    `gorm:"column:bug_client_type"`
	BugPrimaryBusinessId *string    `gorm:"column:bug_primary_business_id"`
	BugDiscoveryMethod   *string    `gorm:"column:bug_discovery_method"`
	BugDiscoveryPhase    *string    `gorm:"column:bug_discovery_phase"`
	BugUpdatedAt         *time.Time `gorm:"column:bug_updated_at"`
	RequirementSummary   *string    `gorm:"column:requirement_summary"`
}

// baseQuery 组装基础范围 + 所有筛选条件（不含 select / order / limit），供列表与计数复用。
func (r *workbenchRepository) baseQuery(ctx context.Context, f WorkbenchFilter) *gorm.DB {
	q := r.db.WithContext(ctx).
		Table("work_items AS wi").
		// work_items 主键已统一为 UUID；关联业务字段仍按现有查询契约用 ::text 比较。
		Joins("LEFT JOIN requirements r ON wi.work_item_type <> 'bug' AND r.id::text = wi.requirement_id AND r.deleted_at IS NULL").
		Joins("LEFT JOIN bug_work_items bwi ON bwi.work_item_id = wi.id").
		Joins("LEFT JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL").
		Joins("LEFT JOIN requirements br ON br.id = b.requirement_id AND br.deleted_at IS NULL").
		Joins("LEFT JOIN users u ON u.id::text = wi.assignee_user_id").
		Joins("LEFT JOIN requirement_nodes n ON n.id::text = wi.requirement_node_id").
		// Requirement 工作项按父需求项目归属空间；Bug 工作项只按 Bug 自身 project 归属空间，不回退继承父需求。
		Joins("LEFT JOIN projects rp ON wi.work_item_type <> 'bug' AND rp.id::text = r.project_id::text AND rp.deleted_at IS NULL").
		Joins("LEFT JOIN spaces rs ON rs.id = rp.space_id AND rs.deleted_at IS NULL").
		Joins("LEFT JOIN projects wp ON wp.id::text = b.project_id::text AND wp.deleted_at IS NULL").
		Joins("LEFT JOIN spaces s ON s.id = wp.space_id AND s.deleted_at IS NULL").
		Where("wi.deleted_at IS NULL").
		Where("wi.status <> ?", "skipped").
		Where("UPPER(COALESCE(r.status, br.status, '')) <> ?", "TERMINATED").
		Where("((wi.work_item_type = ? AND b.id IS NOT NULL) OR (wi.work_item_type <> ? AND r.id IS NOT NULL))", "bug", "bug")

	q = applyConditions(q, f.Conditions, f.ConditionLogic)
	q = applyConditions(q, f.FilterConditions, f.FilterConditionLogic)
	if name := strings.TrimSpace(f.TaskName); name != "" {
		q = q.Where("wi.title ILIKE ?", "%"+name+"%")
	}
	if f.Due != nil && strings.TrimSpace(f.Due.Date) != "" {
		switch f.Due.Op {
		case "before":
			q = q.Where("wi.planned_end_at::date < ?::date", f.Due.Date)
		case "after":
			q = q.Where("wi.planned_end_at::date > ?::date", f.Due.Date)
		default:
			q = q.Where("wi.planned_end_at::date = ?::date", f.Due.Date)
		}
	}
	return q
}

// FindWorkItems 返回一页工作项及命中总数。
func (r *workbenchRepository) FindWorkItems(ctx context.Context, f WorkbenchFilter, sortSpec *WorkbenchSortSpec, page, pageSize int) ([]WorkbenchWorkItemRow, int64, error) {
	if !r.Available() {
		return []WorkbenchWorkItemRow{}, 0, nil
	}

	dedupBugRows := shouldDedupBugRows(f)
	var total int64
	var countErr error
	if dedupBugRows {
		countErr = r.countDedupedWorkItems(ctx, f, &total)
	} else {
		countErr = r.baseQuery(ctx, f).Count(&total).Error
	}
	if countErr != nil {
		return nil, 0, countErr
	}
	if total == 0 {
		return []WorkbenchWorkItemRow{}, 0, nil
	}

	var q *gorm.DB
	if dedupBugRows {
		q = r.dedupedWorkItemsQuery(ctx, f)
		q = applyWorkbenchRowSort(q, sortSpec)
	} else {
		q = r.baseQuery(ctx, f).Select(workbenchSelectSQL())
		q = applySort(q, sortSpec)
	}
	if pageSize > 0 {
		if page < 1 {
			page = 1
		}
		q = q.Limit(pageSize).Offset((page - 1) * pageSize)
	}

	rows := make([]WorkbenchWorkItemRow, 0)
	if err := q.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// Count 返回命中总数（用于分组计数）。
func (r *workbenchRepository) Count(ctx context.Context, f WorkbenchFilter) (int64, error) {
	if !r.Available() {
		return 0, nil
	}
	var total int64
	if shouldDedupBugRows(f) {
		if err := r.countDedupedWorkItems(ctx, f, &total); err != nil {
			return 0, err
		}
		return total, nil
	}
	if err := r.baseQuery(ctx, f).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func (r *workbenchRepository) countDedupedWorkItems(ctx context.Context, f WorkbenchFilter, total *int64) error {
	inner := r.baseQuery(ctx, f).Select(workbenchDedupRowNumberSQL() + " AS workbench_dedup_rn")
	return r.db.WithContext(ctx).
		Table("(?) AS wb", inner).
		Where("wb.workbench_dedup_rn = ?", 1).
		Count(total).Error
}

func (r *workbenchRepository) dedupedWorkItemsQuery(ctx context.Context, f WorkbenchFilter) *gorm.DB {
	inner := r.baseQuery(ctx, f).Select(workbenchSelectSQL() + ", " + workbenchDedupRowNumberSQL() + " AS workbench_dedup_rn")
	return r.db.WithContext(ctx).
		Table("(?) AS wb", inner).
		Where("wb.workbench_dedup_rn = ?", 1)
}

func workbenchSelectSQL() string {
	return `wi.id, wi.title, wi.work_item_type, ` + effectiveStatusSQL + ` AS status, wi.assignee_user_id,
			u.username AS assignee_name,
			wi.planned_start_at, wi.planned_end_at, wi.estimate_days, wi.started_at, wi.completed_at,
			COALESCE(wi.updated_by::text, '') AS work_item_updated_by,
			wi.created_at AS workbench_created_at,
			COALESCE(r.id::text, br.id::text, '') AS requirement_id,
		COALESCE(r.title, br.title, '') AS requirement_title,
		COALESCE(r.priority, br.priority, '') AS requirement_priority,
		r.summary AS requirement_summary,
		` + workbenchBusinessSQL + ` AS business_id,
		` + workbenchSpaceIDSQL + ` AS space_id, ` + workbenchSpaceNameSQL + ` AS space_name,
		COALESCE(n.id::text, '') AS node_id, COALESCE(n.node_code, '') AS node_code, n.title AS node_title,
		b.id::text AS bug_id,
		b.bug_no AS bug_no,
		b.title AS bug_title,
		b.status AS bug_status,
		b.severity AS bug_severity,
		b.bug_type AS bug_type,
		b.client_type AS bug_client_type,
		b.primary_business_id AS bug_primary_business_id,
		b.discovery_method AS bug_discovery_method,
		b.discovery_phase AS bug_discovery_phase,
		b.updated_at AS bug_updated_at`
}

func workbenchDedupRowNumberSQL() string {
	return `ROW_NUMBER() OVER (
		PARTITION BY CASE WHEN wi.work_item_type = 'bug' THEN b.id::text ELSE wi.id::text END
		ORDER BY
			CASE wi.status WHEN 'in_progress' THEN 0 WHEN 'pending' THEN 1 WHEN 'completed' THEN 2 ELSE 3 END,
			wi.updated_at DESC NULLS LAST,
			wi.created_at DESC,
			wi.id
	)`
}

func shouldDedupBugRows(f WorkbenchFilter) bool {
	if filterHasAssigneeCondition(f) {
		return false
	}
	return filterMayIncludeBugRows(f)
}

func filterHasAssigneeCondition(f WorkbenchFilter) bool {
	for _, c := range allWorkbenchConditions(f) {
		if strings.TrimSpace(c.Field) == "assignee" && len(nonEmptyStrings(c.Values)) > 0 {
			return true
		}
	}
	return false
}

func filterMayIncludeBugRows(f WorkbenchFilter) bool {
	conditions := allWorkbenchConditions(f)
	hasExplicitType := false
	for _, c := range conditions {
		t := strings.TrimSpace(c.WorkItemType)
		if t != "" {
			hasExplicitType = true
			if t == "bug" {
				return true
			}
		}
		if isBugDimensionField(c.Field) {
			return true
		}
	}
	return !hasExplicitType
}

func allWorkbenchConditions(f WorkbenchFilter) []WorkbenchFilterCondition {
	if len(f.Conditions) == 0 {
		return f.FilterConditions
	}
	out := make([]WorkbenchFilterCondition, 0, len(f.Conditions)+len(f.FilterConditions))
	out = append(out, f.Conditions...)
	out = append(out, f.FilterConditions...)
	return out
}

func isBugDimensionField(field string) bool {
	switch strings.TrimSpace(field) {
	case "discoverer", "bugTitle", "bugStatus", "severity", "bugType", "clientType", "primaryBusiness", "discoveryMethod", "discoveryPhase", "relatedRequirement":
		return true
	default:
		return false
	}
}

type conditionClause struct {
	sql  string
	args []any
}

func applyConditions(q *gorm.DB, conditions []WorkbenchFilterCondition, logic string) *gorm.DB {
	if len(conditions) == 0 {
		return q
	}
	if strings.EqualFold(strings.TrimSpace(logic), "or") {
		clauses := make([]string, 0, len(conditions))
		args := make([]any, 0)
		for _, c := range conditions {
			clause, ok := conditionSQL(c)
			if !ok {
				continue
			}
			clauses = append(clauses, clause.sql)
			args = append(args, clause.args...)
		}
		if len(clauses) == 0 {
			return q
		}
		return q.Where("("+strings.Join(clauses, " OR ")+")", args...)
	}
	for _, c := range conditions {
		if clause, ok := conditionSQL(c); ok {
			q = q.Where(clause.sql, clause.args...)
		}
	}
	return q
}

func applyCondition(q *gorm.DB, c WorkbenchFilterCondition) *gorm.DB {
	if clause, ok := conditionSQL(c); ok {
		return q.Where(clause.sql, clause.args...)
	}
	return q
}

func conditionSQL(c WorkbenchFilterCondition) (conditionClause, bool) {
	parts := make([]string, 0, 4)
	args := make([]any, 0, 4)
	if sid := strings.TrimSpace(c.SpaceId); sid != "" {
		parts = append(parts, workbenchSpaceIDSQL+" = ?")
		args = append(args, sid)
	}
	if t := strings.TrimSpace(c.WorkItemType); t != "" {
		parts = append(parts, "wi.work_item_type = ?")
		args = append(args, t)
	}
	vals := nonEmptyStrings(c.Values)
	switch c.Field {
	case "assignee":
		if len(vals) > 0 {
			parts, args = appendNullableSetCondition(parts, args, "wi.assignee_user_id", c.Op, vals)
		}
	case "discoverer":
		if len(vals) > 0 {
			parts, args = appendNullableSetCondition(parts, args, "b.discoverer_id", c.Op, vals)
		}
	case "status":
		parts, args = appendSetCondition(parts, args, statusFilterSQL(c.WorkItemType), c.Op, vals)
	case "workbenchGroupStatus":
		parts, args = appendWorkbenchGroupStatusCondition(parts, args, c.Op, vals)
	case "priority":
		parts, args = appendSetCondition(parts, args, "r.priority", c.Op, vals)
	case "bugStatus":
		parts, args = appendSetCondition(parts, args, "b.status", c.Op, vals)
	case "severity":
		parts, args = appendSetCondition(parts, args, "b.severity", c.Op, normalizeBugSeverityValues(vals))
	case "bugType":
		parts, args = appendSetCondition(parts, args, "b.bug_type", c.Op, vals)
	case "clientType":
		parts, args = appendSetCondition(parts, args, "b.client_type", c.Op, vals)
	case "primaryBusiness":
		parts, args = appendSetCondition(parts, args, "b.primary_business_id", c.Op, vals)
	case "discoveryMethod":
		parts, args = appendSetCondition(parts, args, "b.discovery_method", c.Op, vals)
	case "discoveryPhase":
		parts, args = appendSetCondition(parts, args, "b.discovery_phase", c.Op, vals)
	case "relatedRequirement":
		// Bug 关联需求：values 为需求 ID，匹配 bugs.requirement_id。
		parts, args = appendSetCondition(parts, args, "b.requirement_id::text", c.Op, vals)
	case "taskName":
		if len(vals) > 0 {
			v := vals[0]
			switch c.Op {
			case "eq":
				parts = append(parts, "wi.title = ?")
				args = append(args, v)
			case "neq":
				parts = append(parts, "wi.title <> ?")
				args = append(args, v)
			case "nin":
				parts = append(parts, "wi.title NOT ILIKE ?")
				args = append(args, "%"+v+"%")
			default: // in → 包含
				parts = append(parts, "wi.title ILIKE ?")
				args = append(args, "%"+v+"%")
			}
		}
	case "bugTitle":
		if len(vals) > 0 {
			v := vals[0]
			switch c.Op {
			case "eq":
				parts = append(parts, "b.title = ?")
				args = append(args, v)
			case "neq":
				parts = append(parts, "b.title <> ?")
				args = append(args, v)
			case "nin":
				parts = append(parts, "b.title NOT ILIKE ?")
				args = append(args, "%"+v+"%")
			default:
				parts = append(parts, "b.title ILIKE ?")
				args = append(args, "%"+v+"%")
			}
		}
	case "dueDate":
		if len(vals) > 0 {
			v := vals[0]
			switch c.Op {
			case "neq", "nin":
				parts = append(parts, "(wi.planned_end_at IS NULL OR wi.planned_end_at::date <> ?::date)")
				args = append(args, v)
			case "gte":
				parts = append(parts, "wi.planned_end_at::date >= ?::date")
				args = append(args, v)
			case "lte":
				parts = append(parts, "wi.planned_end_at::date <= ?::date")
				args = append(args, v)
			default: // in / eq → 等于该日期，兼容历史保存视图
				parts = append(parts, "wi.planned_end_at::date = ?::date")
				args = append(args, v)
			}
		}
	}
	if len(parts) == 0 {
		return conditionClause{}, false
	}
	return conditionClause{sql: "(" + strings.Join(parts, " AND ") + ")", args: args}, true
}

// applySetCondition 处理 in / nin / eq / neq（优先级、状态等枚举/集合字段）。
func applySetCondition(q *gorm.DB, col, op string, vals []string) *gorm.DB {
	if len(vals) == 0 {
		return q
	}
	switch op {
	case "eq":
		return q.Where(col+" = ?", vals[0])
	case "neq":
		return q.Where(col+" <> ?", vals[0])
	case "nin":
		return q.Where(col+" NOT IN ?", vals)
	default: // in
		return q.Where(col+" IN ?", vals)
	}
}

func appendSetCondition(parts []string, args []any, col, op string, vals []string) ([]string, []any) {
	if len(vals) == 0 {
		return parts, args
	}
	switch op {
	case "eq":
		return append(parts, col+" = ?"), append(args, vals[0])
	case "neq":
		return append(parts, col+" <> ?"), append(args, vals[0])
	case "nin":
		return append(parts, col+" NOT IN ?"), append(args, vals)
	default: // in
		return append(parts, col+" IN ?"), append(args, vals)
	}
}

func appendWorkbenchGroupStatusCondition(parts []string, args []any, op string, vals []string) ([]string, []any) {
	workVals, bugVals := splitWorkbenchGroupStatusValues(vals)
	includeParts := make([]string, 0, 2)
	includeArgs := make([]any, 0, 2)
	if len(workVals) > 0 {
		includeParts = append(includeParts, "(wi.work_item_type <> 'bug' AND wi.status IN ?)")
		includeArgs = append(includeArgs, workVals)
	}
	if len(bugVals) > 0 {
		includeParts = append(includeParts, "(wi.work_item_type = 'bug' AND b.status IN ?)")
		includeArgs = append(includeArgs, bugVals)
	}
	if len(includeParts) == 0 {
		return parts, args
	}
	expr := "(" + strings.Join(includeParts, " OR ") + ")"
	switch op {
	case "neq", "nin":
		return append(parts, "NOT "+expr), append(args, includeArgs...)
	default:
		return append(parts, expr), append(args, includeArgs...)
	}
}

func splitWorkbenchGroupStatusValues(vals []string) ([]string, []string) {
	workSet := map[string]struct{}{}
	bugSet := map[string]struct{}{}
	for _, v := range vals {
		key := strings.TrimSpace(v)
		if key == "" {
			continue
		}
		switch key {
		case "pending", "in_progress":
			workSet[key] = struct{}{}
			for _, status := range workbenchOpenBugStatuses {
				bugSet[status] = struct{}{}
			}
		case "completed":
			workSet[key] = struct{}{}
			bugSet["closed"] = struct{}{}
		case "closed":
			bugSet["closed"] = struct{}{}
		default:
			if containsString(allBugStatuses, key) {
				bugSet[key] = struct{}{}
			} else {
				workSet[key] = struct{}{}
			}
		}
	}
	return mapKeys(workSet), mapKeys(bugSet)
}

func mapKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func containsString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

func normalizeBugSeverityValues(vals []string) []string {
	if len(vals) == 0 {
		return vals
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		key := strings.ToLower(strings.TrimSpace(v))
		if raw, ok := bugSeverityRawByLabel[key]; ok {
			out = append(out, raw)
			continue
		}
		if key != "" {
			out = append(out, key)
		}
	}
	return out
}

func applyNullableSetCondition(q *gorm.DB, col, op string, vals []string) *gorm.DB {
	if len(vals) == 0 {
		return q
	}
	switch op {
	case "eq":
		return q.Where(col+" = ?", vals[0])
	case "neq":
		return q.Where(col+" IS NULL OR "+col+" <> ?", vals[0])
	case "nin":
		return q.Where(col+" IS NULL OR "+col+" NOT IN ?", vals)
	default: // in
		return q.Where(col+" IN ?", vals)
	}
}

func appendNullableSetCondition(parts []string, args []any, col, op string, vals []string) ([]string, []any) {
	if len(vals) == 0 {
		return parts, args
	}
	switch op {
	case "eq":
		return append(parts, col+" = ?"), append(args, vals[0])
	case "neq":
		return append(parts, "("+col+" IS NULL OR "+col+" <> ?)"), append(args, vals[0])
	case "nin":
		return append(parts, "("+col+" IS NULL OR "+col+" NOT IN ?)"), append(args, vals)
	default: // in
		return append(parts, col+" IN ?"), append(args, vals)
	}
}

func applySort(q *gorm.DB, s *WorkbenchSortSpec) *gorm.DB {
	field, order := "dueDate", "asc"
	if s != nil {
		if strings.TrimSpace(s.Field) != "" {
			field = s.Field
		}
		if strings.TrimSpace(s.Order) != "" {
			order = s.Order
		}
	}
	dir := "ASC"
	if strings.EqualFold(order, "desc") {
		dir = "DESC"
	}
	switch field {
	case "taskTitle":
		return withTypeOrder(q).Order("wi.title " + dir)
	case "assignee":
		return withTypeOrder(q).Order("u.username " + dir + " NULLS LAST")
	case "status":
		return withTypeOrder(q).Order("CASE WHEN wi.work_item_type = 'bug' THEN " + ordinalCaseSQL("b.status", bugStatusOrdinal) + " ELSE " + ordinalCaseSQL("wi.status", statusOrdinal) + " END " + dir)
	default: // dueDate
		return withTypeOrder(q).
			Order(ordinalCaseSQL("b.severity", bugSeverityOrdinal) + " ASC").
			Order("wi.planned_end_at " + dir + " NULLS LAST").
			Order("wi.created_at DESC")
	}
}

func applyWorkbenchRowSort(q *gorm.DB, s *WorkbenchSortSpec) *gorm.DB {
	field, order := "dueDate", "asc"
	if s != nil {
		if strings.TrimSpace(s.Field) != "" {
			field = s.Field
		}
		if strings.TrimSpace(s.Order) != "" {
			order = s.Order
		}
	}
	dir := "ASC"
	if strings.EqualFold(order, "desc") {
		dir = "DESC"
	}
	switch field {
	case "taskTitle":
		return withWorkbenchRowTypeOrder(q).Order("wb.title " + dir)
	case "assignee":
		return withWorkbenchRowTypeOrder(q).Order("wb.assignee_name " + dir + " NULLS LAST")
	case "status":
		return withWorkbenchRowTypeOrder(q).Order("CASE WHEN wb.work_item_type = 'bug' THEN " + ordinalCaseSQL("wb.bug_status", bugStatusOrdinal) + " ELSE " + ordinalCaseSQL("wb.status", statusOrdinal) + " END " + dir)
	default: // dueDate
		return withWorkbenchRowTypeOrder(q).
			Order(ordinalCaseSQL("wb.bug_severity", bugSeverityOrdinal) + " ASC").
			Order("wb.planned_end_at " + dir + " NULLS LAST").
			Order("wb.workbench_created_at DESC").
			Order("wb.id ASC")
	}
}

func statusFilterSQL(workItemType string) string {
	switch strings.TrimSpace(workItemType) {
	case "bug":
		return "b.status"
	case "requirement":
		return "wi.status"
	default:
		return effectiveStatusSQL
	}
}

func withTypeOrder(q *gorm.DB) *gorm.DB {
	return q.Order("CASE WHEN wi.work_item_type = 'bug' THEN 1 ELSE 0 END ASC")
}

func withWorkbenchRowTypeOrder(q *gorm.DB) *gorm.DB {
	return q.Order("CASE WHEN wb.work_item_type = 'bug' THEN 1 ELSE 0 END ASC")
}

// ordinalCaseSQL 生成 CASE 表达式把枚举映射为序号（枚举键与列名均为内部常量，无注入风险）。
func ordinalCaseSQL(col string, pairs []ordinalPair) string {
	var b strings.Builder
	b.WriteString("CASE " + col)
	for _, p := range pairs {
		b.WriteString(fmt.Sprintf(" WHEN '%s' THEN %d", p.key, p.ord))
	}
	b.WriteString(" ELSE 99 END")
	return b.String()
}

func nonEmptyStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// WorkbenchDocRow 任务生成文档原始行（来自 task_artifacts）。
type WorkbenchDocRow struct {
	WorkItemId        string    `gorm:"column:work_item_id"`
	Id                string    `gorm:"column:id"`
	ArtifactId        string    `gorm:"column:artifact_id"`
	TaskId            string    `gorm:"column:task_id"`
	Name              string    `gorm:"column:name"`
	FileName          string    `gorm:"column:file_name"`
	Format            string    `gorm:"column:format"`
	MimeType          string    `gorm:"column:mime_type"`
	PreviewSource     string    `gorm:"column:preview_source"`
	UpdatedBy         string    `gorm:"column:updated_by"`
	UpdatedByName     string    `gorm:"column:updated_by_name"`
	TaskNo            string    `gorm:"column:task_no"`
	TaskType          string    `gorm:"column:task_type"`
	ResultSummary     string    `gorm:"column:result_summary"`
	GeneratedMaterial string    `gorm:"column:generated_material"`
	CreatedAt         time.Time `gorm:"column:created_at"`
	UpdatedAt         time.Time `gorm:"column:updated_at"`
}

// FindDocsByWorkItems 按 work_item_id 批量取任务生成文档，分组返回。
func (r *workbenchRepository) FindDocsByWorkItems(ctx context.Context, ids []string) (map[string][]WorkbenchDocRow, error) {
	out := make(map[string][]WorkbenchDocRow)
	if !r.Available() || len(ids) == 0 {
		return out, nil
	}
	outRows := make([]WorkbenchDocRow, 0)
	err := r.db.WithContext(ctx).
		Table("task_artifacts AS a").
		Select(`COALESCE(a.work_item_id, t.work_item_id) AS work_item_id,
			a.id,
			a.id AS artifact_id,
			COALESCE(t.id::text, a.task_id::text, '') AS task_id,
			COALESCE(NULLIF(TRIM(a.title), ''), NULLIF(TRIM(a.file_name), ''), a.id::text) AS name,
			COALESCE(a.file_name, '') AS file_name,
			COALESCE(a.format, '') AS format,
			COALESCE(a.mime_type, '') AS mime_type,
			COALESCE(so.object_key, '') AS preview_source,
			COALESCE(a.updated_by::text, '') AS updated_by,
			COALESCE(uu.username, a.updated_by::text, '') AS updated_by_name,
			COALESCE(t.task_no, '') AS task_no,
			COALESCE(t.task_type, '') AS task_type,
			COALESCE(t.result_summary::text, '') AS result_summary,
			COALESCE(t.generated_material::text, '') AS generated_material,
			a.created_at,
			a.updated_at`).
		Joins("JOIN storage_objects AS so ON so.id = a.storage_object_id").
		Joins("LEFT JOIN requirement_tasks AS t ON t.id::text = a.task_id::text AND t.deleted_at IS NULL").
		Joins("LEFT JOIN users AS uu ON uu.id = a.updated_by").
		Where("COALESCE(a.work_item_id, t.work_item_id) IN ?", ids).
		Where("a.deleted_at IS NULL").
		Where("a.status = ?", "ACTIVE").
		Where("UPPER(a.artifact_type) = ?", "FINAL").
		Order("a.updated_at DESC NULLS LAST").
		Order("a.created_at DESC").
		Scan(&outRows).Error
	if err != nil {
		return nil, err
	}

	for _, d := range outRows {
		out[d.WorkItemId] = append(out[d.WorkItemId], d)
	}
	for workItemID := range out {
		sort.SliceStable(out[workItemID], func(i, j int) bool {
			return docRowSortAt(out[workItemID][i]).After(docRowSortAt(out[workItemID][j]))
		})
	}
	return out, nil
}

// FindLatestDocsByWorkItems 按 work_item_id 批量取最新产物，供 Bug 工作项展示“最终产物”。
func (r *workbenchRepository) FindLatestDocsByWorkItems(ctx context.Context, ids []string) (map[string][]WorkbenchDocRow, error) {
	out := make(map[string][]WorkbenchDocRow)
	if !r.Available() || len(ids) == 0 {
		return out, nil
	}
	outRows := make([]WorkbenchDocRow, 0)
	ranked := r.db.WithContext(ctx).
		Table("task_artifacts AS a").
		Select(`COALESCE(a.work_item_id, t.work_item_id) AS work_item_id,
			a.id,
			a.id AS artifact_id,
			COALESCE(t.id::text, a.task_id::text, '') AS task_id,
			COALESCE(NULLIF(TRIM(a.title), ''), NULLIF(TRIM(a.file_name), ''), a.id::text) AS name,
			COALESCE(a.file_name, '') AS file_name,
			COALESCE(a.format, '') AS format,
			COALESCE(a.mime_type, '') AS mime_type,
			COALESCE(so.object_key, '') AS preview_source,
			COALESCE(a.updated_by::text, '') AS updated_by,
			COALESCE(uu.username, a.updated_by::text, '') AS updated_by_name,
			COALESCE(t.task_no, '') AS task_no,
			COALESCE(t.task_type, '') AS task_type,
			COALESCE(t.result_summary::text, '') AS result_summary,
			COALESCE(t.generated_material::text, '') AS generated_material,
			a.created_at,
			a.updated_at,
			ROW_NUMBER() OVER (
				PARTITION BY COALESCE(a.work_item_id, t.work_item_id)
				ORDER BY a.updated_at DESC NULLS LAST, a.created_at DESC
			) AS rn`).
		Joins("JOIN storage_objects AS so ON so.id = a.storage_object_id").
		Joins("LEFT JOIN requirement_tasks AS t ON t.id::text = a.task_id::text AND t.deleted_at IS NULL").
		Joins("LEFT JOIN users AS uu ON uu.id = a.updated_by").
		Where("COALESCE(a.work_item_id, t.work_item_id) IN ?", ids).
		Where("a.deleted_at IS NULL").
		Where("a.status = ?", "ACTIVE")

	err := r.db.WithContext(ctx).
		Table("(?) AS ranked_docs", ranked).
		Where("ranked_docs.rn = ?", 1).
		Order("ranked_docs.updated_at DESC NULLS LAST").
		Order("ranked_docs.created_at DESC").
		Scan(&outRows).Error
	if err != nil {
		return nil, err
	}

	for _, d := range outRows {
		out[d.WorkItemId] = append(out[d.WorkItemId], d)
	}
	return out, nil
}

type workbenchUserNameRow struct {
	ID       string `gorm:"column:id"`
	Username string `gorm:"column:username"`
}

func (r *workbenchRepository) FindUserNamesByIDs(ctx context.Context, ids []string) (map[string]string, error) {
	out := make(map[string]string)
	if !r.Available() || len(ids) == 0 {
		return out, nil
	}
	ids = nonEmptyStrings(ids)
	if len(ids) == 0 {
		return out, nil
	}
	rows := make([]workbenchUserNameRow, 0, len(ids))
	err := r.db.WithContext(ctx).
		Table("users").
		Select("id::text AS id, COALESCE(NULLIF(TRIM(username), ''), id::text) AS username").
		Where("id::text IN ?", ids).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		id := strings.TrimSpace(row.ID)
		if id == "" {
			continue
		}
		out[id] = strings.TrimSpace(row.Username)
	}
	return out, nil
}

func docRowSortAt(row WorkbenchDocRow) time.Time {
	if !row.UpdatedAt.IsZero() {
		return row.UpdatedAt
	}
	return row.CreatedAt
}
