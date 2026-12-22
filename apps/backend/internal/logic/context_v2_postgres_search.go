package logic

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	contextsearch "gateai_aicp/packages/context-search"

	"gorm.io/gorm"
)

const contextV2PostgresRendererVersion = 1

const contextV2PostgresBugSearchExpr = `(coalesce(b.bug_no, '') || ' ' || coalesce(b.title, '') || ' ' || coalesce(b.description, '') || ' ' || coalesce(b.expected_result, '') || ' ' || coalesce(b.actual_result, '') || ' ' || coalesce(b.resolution::text, '') || ' ' || coalesce(b.note, ''))`

var contextV2PostgresObjectTypes = map[string]struct{}{
	"project": {}, "requirement": {}, "bug": {}, "phase": {}, "node": {},
	"work_item": {}, "requirement_task": {}, "document": {}, "comment": {},
}

type contextV2PostgresLane struct{ logic *ContextV2Logic }

func (*contextV2PostgresLane) Name() string { return "postgres" }

type contextV2PostgresRow struct {
	ObjectType    string    `gorm:"column:object_type"`
	ObjectID      string    `gorm:"column:object_id"`
	RequirementID string    `gorm:"column:requirement_id"`
	ProjectID     string    `gorm:"column:project_id"`
	Title         string    `gorm:"column:title"`
	PathText      string    `gorm:"column:path_text"`
	Code          string    `gorm:"column:code"`
	Status        string    `gorm:"column:status"`
	Kind          string    `gorm:"column:kind"`
	Priority      string    `gorm:"column:priority"`
	AssigneeID    string    `gorm:"column:assignee_id"`
	Body          string    `gorm:"column:body"`
	Body2         string    `gorm:"column:body2"`
	Body3         string    `gorm:"column:body3"`
	Body4         string    `gorm:"column:body4"`
	Format        string    `gorm:"column:format"`
	Checksum      string    `gorm:"column:checksum"`
	VersionNo     int64     `gorm:"column:version_no"`
	CreatedAt     time.Time `gorm:"column:created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

func (lane *contextV2PostgresLane) Search(ctx context.Context, plan *contextV2SearchPlan, query string, limit int) ([]contextV2Candidate, error) {
	l := lane.logic
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, ErrContextSourceUnavailable
	}
	if plan == nil || plan.Request == nil {
		return nil, ErrContextV2SearchCursorInvalid
	}
	if err := l.contextV2ResolvePostgresAssignee(ctx, plan); err != nil {
		return nil, err
	}
	rows := make([]contextV2PostgresRow, 0, limit*2)
	for _, objectType := range plan.Request.ObjectTypes {
		if _, supported := contextV2PostgresObjectTypes[objectType]; !supported {
			continue
		}
		found, err := l.contextV2FindPostgresRows(ctx, plan, objectType, query, "", limit)
		if err != nil {
			return nil, err
		}
		rows = append(rows, found...)
	}
	candidates := make([]contextV2Candidate, 0, len(rows))
	for _, row := range rows {
		content, ok := row.render()
		if !ok || strings.TrimSpace(content) == "" {
			continue
		}
		lineCount := contextV2LineCount(content)
		candidate := contextV2Candidate{
			Lane: lane.Name(), Reader: "postgres", PublicObjectType: row.ObjectType, PublicObjectID: row.ObjectID,
			SourceType: row.ObjectType, SourceID: row.ObjectID, Title: row.Title, PathText: row.PathText,
			Content: content, RequirementID: row.RequirementID, Revision: row.revision(),
			ContentHash: contextV2SHA256(content), StartLine: 1, EndLine: lineCount,
			AllowedStartLine: 1, AllowedEndLine: lineCount,
			LocalScore: contextV2LocalRelevance(0, row.Title, row.PathText, content, query),
		}
		candidates = append(candidates, candidate)
	}
	candidates = contextV2RankLocalCandidates(candidates)
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates, nil
}

func (l *ContextV2Logic) contextV2ResolvePostgresAssignee(ctx context.Context, plan *contextV2SearchPlan) error {
	if plan.AssigneeReady || strings.TrimSpace(plan.Request.Assignee) == "" {
		plan.AssigneeReady = true
		return nil
	}
	raw := strings.TrimSpace(plan.Request.Assignee)
	if strings.EqualFold(raw, "me") {
		plan.AssigneeID, plan.AssigneeReady = plan.UserID, true
		return nil
	}
	var ids []string
	err := l.svcCtx.DefaultDB.WithContext(ctx).Table("users AS u").
		Select("u.id::text").
		Where("u.deleted_at IS NULL AND u.status = 'ACTIVE'").
		Where("u.id::text = ? OR lower(u.username) = lower(?) OR lower(u.user_key) = lower(?)", raw, raw, raw).
		Order("u.id ASC").Limit(2).Scan(&ids).Error
	if err != nil {
		return err
	}
	if len(ids) != 1 {
		return fmt.Errorf("%w: filters.assignee must resolve to exactly one active user", ErrAgentValidation)
	}
	plan.AssigneeID, plan.AssigneeReady = ids[0], true
	return nil
}

func (l *ContextV2Logic) contextV2FindPostgresRows(
	ctx context.Context,
	plan *contextV2SearchPlan,
	objectType string,
	queryText string,
	exactID string,
	limit int,
) ([]contextV2PostgresRow, error) {
	if limit < 1 {
		limit = 1
	}
	switch objectType {
	case "project":
		return l.contextV2FindPostgresProjects(ctx, plan, queryText, exactID, limit)
	case "requirement":
		return l.contextV2FindPostgresRequirements(ctx, plan, queryText, exactID, limit)
	case "bug":
		return l.contextV2FindPostgresBugs(ctx, plan, queryText, exactID, limit)
	case "phase":
		return l.contextV2FindPostgresRequirementChildren(ctx, plan, queryText, exactID, limit, contextV2PostgresPhaseSpec)
	case "node":
		return l.contextV2FindPostgresRequirementChildren(ctx, plan, queryText, exactID, limit, contextV2PostgresNodeSpec)
	case "work_item":
		return l.contextV2FindPostgresRequirementChildren(ctx, plan, queryText, exactID, limit, contextV2PostgresWorkItemSpec)
	case "requirement_task":
		return l.contextV2FindPostgresRequirementChildren(ctx, plan, queryText, exactID, limit, contextV2PostgresTaskSpec)
	case "document":
		return l.contextV2FindPostgresDocuments(ctx, plan, queryText, exactID, limit)
	case "comment":
		return l.contextV2FindPostgresComments(ctx, plan, queryText, exactID, limit)
	default:
		return []contextV2PostgresRow{}, nil
	}
}

func (l *ContextV2Logic) contextV2FindPostgresProjects(ctx context.Context, plan *contextV2SearchPlan, queryText, exactID string, limit int) ([]contextV2PostgresRow, error) {
	q := l.svcCtx.DefaultDB.WithContext(ctx).Table("projects AS p").
		Where("p.deleted_at IS NULL")
	if !IsAdminFromCtx(l.ctx) {
		condition, args, err := NewContextV1Logic(l.ctx, l.svcCtx).contextV1ProjectReadableCondition()
		if err != nil {
			return nil, err
		}
		q = q.Where(condition, args...)
	}
	var inScope bool
	q, inScope = contextV2ApplyProjectScope(q, plan)
	if !inScope {
		return []contextV2PostgresRow{}, nil
	}
	if scoped, allowed := contextV2ApplyPostgresSources(q, plan, "project", "p.id::text", ""); allowed {
		q = scoped
	} else {
		return []contextV2PostgresRow{}, nil
	}
	q = contextV2ApplyPostgresFilters(q, plan, "p.status", "", "p.created_at")
	const searchExpr = `(coalesce(p.project_key, '') || ' ' || coalesce(p.project_code, '') || ' ' || coalesce(p.name, '') || ' ' || coalesce(p.description, '') || ' ' || coalesce(p.background, '') || ' ' || coalesce(p.include_scope, '') || ' ' || coalesce(p.exclude_scope, '') || ' ' || coalesce(p.business_goal, '') || ' ' || coalesce(p.positioning, '') || ' ' || coalesce(p.benefit_achievement, ''))`
	q = contextV2ApplyPostgresLookup(q, queryText, exactID, "p.id::text", "coalesce(p.project_key, p.project_code, '')", "p.name", searchExpr, plan.ExactEnabled)
	var rows []contextV2PostgresRow
	err := q.Select(`'project' AS object_type, p.id::text AS object_id, '' AS requirement_id,
		p.id::text AS project_id, coalesce(p.name, '') AS title,
		coalesce(p.name, '') AS path_text,
		coalesce(p.project_key, p.project_code, '') AS code, coalesce(p.status, '') AS status,
		coalesce(p.project_type, '') AS kind, coalesce(p.priority, '') AS priority,
		coalesce(p.owner_user_id::text, '') AS assignee_id, coalesce(p.description, '') AS body,
		coalesce(p.background, '') AS body2,
		concat_ws(E'\n\n', nullif(p.business_goal, ''), nullif(p.positioning, ''), nullif(p.benefit_achievement, '')) AS body3,
		concat_ws(E'\n\n', nullif(p.include_scope, ''), nullif(p.exclude_scope, '')) AS body4,
		'' AS format, '' AS checksum, 0::bigint AS version_no, p.created_at, p.updated_at`).
		Order("p.updated_at DESC, p.id ASC").Limit(limit).Scan(&rows).Error
	return rows, err
}

func contextV2ApplyProjectScope(q *gorm.DB, plan *contextV2SearchPlan) (*gorm.DB, bool) {
	scope := plan.Request.Scope
	switch scope.ObjectType {
	case "workspace":
		return q, true
	case "business":
		return q.Where(`p.business_id = ? OR EXISTS (
			SELECT 1 FROM project_business pb_scope
			WHERE pb_scope.project_id = p.id AND pb_scope.business_id = ?
		)`, scope.ObjectID, scope.ObjectID), true
	case "space":
		return q.Where("p.space_id = ?", scope.ObjectID), true
	case "project":
		return q.Where("p.id = ?", scope.ObjectID), true
	case "bug":
		return q.Where(`EXISTS (
			SELECT 1 FROM bugs b_scope
			LEFT JOIN requirements r_scope ON r_scope.id = b_scope.requirement_id AND r_scope.deleted_at IS NULL
			WHERE b_scope.id = ? AND b_scope.deleted_at IS NULL
			AND (b_scope.project_id = p.id OR r_scope.project_id = p.id)
		)`, scope.ObjectID), true
	default:
		if len(plan.RequirementIDs) == 0 {
			return q, false
		}
		return q.Where(`EXISTS (
			SELECT 1 FROM requirements r_scope
			WHERE r_scope.project_id = p.id AND r_scope.deleted_at IS NULL AND r_scope.id IN ?
		)`, plan.RequirementIDs), true
	}
}

func (l *ContextV2Logic) contextV2FindPostgresRequirements(ctx context.Context, plan *contextV2SearchPlan, queryText, exactID string, limit int) ([]contextV2PostgresRow, error) {
	if len(plan.RequirementIDs) == 0 {
		return []contextV2PostgresRow{}, nil
	}
	q := l.svcCtx.DefaultDB.WithContext(ctx).Table("requirements AS r").
		Where("r.deleted_at IS NULL AND r.id IN ?", plan.RequirementIDs)
	if scoped, allowed := contextV2ApplyPostgresSources(q, plan, "requirement", "r.id::text", ""); allowed {
		q = scoped
	} else {
		return []contextV2PostgresRow{}, nil
	}
	q = contextV2ApplyPostgresFilters(q, plan, "r.status", "", "r.created_at")
	const searchExpr = `(coalesce(r.requirement_no, '') || ' ' || coalesce(r.title, '') || ' ' || coalesce(r.description, '') || ' ' || coalesce(r.summary, '') || ' ' || coalesce(r.terminate_reason, ''))`
	q = contextV2ApplyPostgresLookup(q, queryText, exactID, "r.id::text", "r.requirement_no", "r.title", searchExpr, plan.ExactEnabled)
	var rows []contextV2PostgresRow
	err := q.Select(`'requirement' AS object_type, r.id::text AS object_id, r.id::text AS requirement_id,
		coalesce(r.project_id::text, '') AS project_id, coalesce(r.title, '') AS title,
		coalesce(r.title, '') AS path_text,
		coalesce(r.requirement_no, '') AS code, coalesce(r.status, '') AS status,
		coalesce(r.requirement_type, '') AS kind, coalesce(r.priority, '') AS priority,
		coalesce(r.pm_user_id::text, '') AS assignee_id, coalesce(r.description, '') AS body,
		coalesce(r.summary, '') AS body2, coalesce(r.terminate_reason, '') AS body3, '' AS body4,
		'' AS format, '' AS checksum, 0::bigint AS version_no, r.created_at, r.updated_at`).
		Order("r.updated_at DESC, r.id ASC").Limit(limit).Scan(&rows).Error
	return rows, err
}

func (l *ContextV2Logic) contextV2FindPostgresBugs(ctx context.Context, plan *contextV2SearchPlan, queryText, exactID string, limit int) ([]contextV2PostgresRow, error) {
	q := l.svcCtx.DefaultDB.WithContext(ctx).Table("bugs AS b").
		Joins("LEFT JOIN requirements r ON r.id = b.requirement_id AND r.deleted_at IS NULL").
		Joins("LEFT JOIN projects p ON p.id = coalesce(b.project_id, r.project_id) AND p.deleted_at IS NULL").
		Where("b.deleted_at IS NULL")
	if !IsAdminFromCtx(l.ctx) {
		condition, args, err := NewContextV1Logic(l.ctx, l.svcCtx).contextV1BugReadableCondition()
		if err != nil {
			return nil, err
		}
		q = q.Where(condition, args...)
	}
	var inScope bool
	q, inScope = contextV2ApplyBugScope(q, plan)
	if !inScope {
		return []contextV2PostgresRow{}, nil
	}
	if scoped, allowed := contextV2ApplyPostgresSources(q, plan, "bug", "b.id::text", "b.requirement_id::text"); allowed {
		q = scoped
	} else {
		return []contextV2PostgresRow{}, nil
	}
	q = contextV2ApplyPostgresFilters(q, plan, "b.status", "", "b.created_at")
	if plan.Request.Assignee != "" {
		q = q.Where(`EXISTS (
			SELECT 1 FROM bug_work_items bwi_filter
			JOIN work_items wi_filter ON wi_filter.id = bwi_filter.work_item_id AND wi_filter.deleted_at IS NULL
			WHERE bwi_filter.bug_id = b.id AND wi_filter.assignee_user_id = ?
		)`, plan.AssigneeID)
	}
	q = contextV2ApplyPostgresLookup(q, queryText, exactID, "b.id::text", "b.bug_no", "b.title", contextV2PostgresBugSearchExpr, plan.ExactEnabled)
	var rows []contextV2PostgresRow
	err := q.Select(`'bug' AS object_type, b.id::text AS object_id, coalesce(b.requirement_id::text, '') AS requirement_id,
		coalesce(coalesce(b.project_id, r.project_id)::text, '') AS project_id, coalesce(b.title, '') AS title,
		coalesce(b.title, '') AS path_text,
		coalesce(b.bug_no, '') AS code, coalesce(b.status, '') AS status, coalesce(b.bug_type, '') AS kind,
		coalesce(b.severity, '') AS priority, coalesce(b.assignee_user_id::text, '') AS assignee_id,
		coalesce(b.description, '') AS body, coalesce(b.expected_result, '') AS body2,
		coalesce(b.actual_result, '') AS body3, concat_ws(E'\n\n', nullif(b.resolution::text, ''), nullif(b.note, '')) AS body4,
		'' AS format, '' AS checksum, 0::bigint AS version_no, b.created_at, b.updated_at`).
		Order("b.updated_at DESC, b.id ASC").Limit(limit).Scan(&rows).Error
	return rows, err
}

func contextV2ApplyBugScope(q *gorm.DB, plan *contextV2SearchPlan) (*gorm.DB, bool) {
	scope := plan.Request.Scope
	switch scope.ObjectType {
	case "workspace":
		return q, true
	case "business":
		return q.Where(`b.primary_business_id = ?
			OR EXISTS (SELECT 1 FROM bug_business bb_scope WHERE bb_scope.bug_id = b.id AND bb_scope.business_id = ?)
			OR r.business_id = ? OR p.business_id = ?`, scope.ObjectID, scope.ObjectID, scope.ObjectID, scope.ObjectID), true
	case "space":
		return q.Where("p.space_id = ?", scope.ObjectID), true
	case "project":
		return q.Where("b.project_id = ? OR r.project_id = ?", scope.ObjectID, scope.ObjectID), true
	case "bug":
		return q.Where("b.id = ?", scope.ObjectID), true
	default:
		if len(plan.RequirementIDs) == 0 {
			return q, false
		}
		return q.Where("b.requirement_id IN ?", plan.RequirementIDs), true
	}
}

type contextV2PostgresChildSpec struct {
	ObjectType, Table, Alias, IDExpr, RequirementExpr, CodeExpr, TitleExpr, SearchExpr, SelectExpr string
	StatusExpr, AssigneeExpr, CreatedExpr, OrderExpr                                               string
	RequirementIDIsText                                                                            bool
}

var contextV2PostgresPhaseSpec = contextV2PostgresChildSpec{
	ObjectType: "phase", Table: "requirement_phases AS child", Alias: "child", IDExpr: "child.id::text", RequirementExpr: "child.requirement_id", CodeExpr: "child.phase_code", TitleExpr: "child.phase_name",
	SearchExpr: `(coalesce(child.phase_code, '') || ' ' || coalesce(child.phase_name, '') || ' ' || coalesce(child.summary, ''))`,
	StatusExpr: "child.status", CreatedExpr: "child.created_at", OrderExpr: "child.updated_at DESC, child.id ASC",
	SelectExpr: `'phase' AS object_type, child.id::text AS object_id, child.requirement_id::text AS requirement_id,
		coalesce(r.project_id::text, '') AS project_id, coalesce(child.phase_name, '') AS title,
		concat_ws(' / ', nullif(r.title, ''), nullif(child.phase_name, '')) AS path_text,
		coalesce(child.phase_code, '') AS code, coalesce(child.status, '') AS status, '' AS kind, '' AS priority,
		'' AS assignee_id, coalesce(child.summary, '') AS body, '' AS body2, '' AS body3, '' AS body4,
		'' AS format, '' AS checksum, 0::bigint AS version_no, child.created_at, child.updated_at`,
}

var contextV2PostgresNodeSpec = contextV2PostgresChildSpec{
	ObjectType: "node", Table: "requirement_nodes AS child", Alias: "child", IDExpr: "child.id::text", RequirementExpr: "child.requirement_id", CodeExpr: "child.node_code", TitleExpr: "child.title",
	SearchExpr: `(coalesce(child.node_code, '') || ' ' || coalesce(child.title, '') || ' ' || coalesce(child.description, '') || ' ' || coalesce(child.input_context::text, '') || ' ' || coalesce(child.output_summary::text, ''))`,
	StatusExpr: "child.status", AssigneeExpr: "child.assignee_user_id", CreatedExpr: "child.created_at", OrderExpr: "child.updated_at DESC, child.id ASC",
	SelectExpr: `'node' AS object_type, child.id::text AS object_id, child.requirement_id::text AS requirement_id,
		coalesce(r.project_id::text, '') AS project_id, coalesce(child.title, '') AS title,
		concat_ws(' / ', nullif(r.title, ''), nullif(child.title, '')) AS path_text,
		coalesce(child.node_code, '') AS code, coalesce(child.status, '') AS status, coalesce(child.node_type, '') AS kind,
		'' AS priority, coalesce(child.assignee_user_id::text, '') AS assignee_id, coalesce(child.description, '') AS body,
		coalesce(child.input_context::text, '') AS body2, coalesce(child.output_summary::text, '') AS body3, '' AS body4,
		'' AS format, '' AS checksum, 0::bigint AS version_no, child.created_at, child.updated_at`,
}

var contextV2PostgresWorkItemSpec = contextV2PostgresChildSpec{
	ObjectType: "work_item", Table: "work_items AS child", Alias: "child", IDExpr: "child.id::text", RequirementExpr: "child.requirement_id", CodeExpr: "child.id::text", TitleExpr: "child.title",
	SearchExpr: `(coalesce(child.title, '') || ' ' || coalesce(nullif(child.description, ''), child.extra::jsonb #>> '{agent_fields,description}', '') || ' ' || coalesce(child.status, ''))`,
	StatusExpr: "child.status", AssigneeExpr: "child.assignee_user_id", CreatedExpr: "child.created_at", OrderExpr: "child.updated_at DESC, child.id ASC",
	RequirementIDIsText: true,
	SelectExpr: `'work_item' AS object_type, child.id::text AS object_id, child.requirement_id::text AS requirement_id,
		coalesce(r.project_id::text, '') AS project_id, coalesce(child.title, '') AS title,
		concat_ws(' / ', nullif(r.title, ''), nullif(child.title, '')) AS path_text,
		child.id::text AS code, coalesce(child.status, '') AS status, coalesce(child.work_item_type, '') AS kind,
		coalesce(child.extra::jsonb #>> '{agent_fields,priority}', '') AS priority,
		coalesce(child.assignee_user_id::text, '') AS assignee_id,
		coalesce(nullif(child.description, ''), child.extra::jsonb #>> '{agent_fields,description}', '') AS body,
		'' AS body2, '' AS body3, '' AS body4, '' AS format, '' AS checksum, 0::bigint AS version_no,
		child.created_at, child.updated_at`,
}

var contextV2PostgresTaskSpec = contextV2PostgresChildSpec{
	ObjectType: "requirement_task", Table: "requirement_tasks AS child", Alias: "child", IDExpr: "child.id::text", RequirementExpr: "child.requirement_id", CodeExpr: "child.task_no", TitleExpr: "child.task_no",
	SearchExpr: `(coalesce(child.task_no, '') || ' ' || coalesce(child.prompt, '') || ' ' || coalesce(child.result_summary::text, '') || ' ' || coalesce(child.generated_material::text, '') || ' ' || coalesce(child.error_message, ''))`,
	StatusExpr: "child.status", AssigneeExpr: "child.assignee_user_id", CreatedExpr: "child.created_at", OrderExpr: "child.updated_at DESC, child.id ASC",
	SelectExpr: `'requirement_task' AS object_type, child.id::text AS object_id, child.requirement_id::text AS requirement_id,
		coalesce(r.project_id::text, '') AS project_id, coalesce(nullif(child.task_no, ''), child.id::text) AS title,
		concat_ws(' / ', nullif(r.title, ''), nullif(child.task_no, '')) AS path_text,
		coalesce(child.task_no, '') AS code, coalesce(child.status, '') AS status, coalesce(child.task_type, '') AS kind,
		'' AS priority, coalesce(child.assignee_user_id::text, '') AS assignee_id, coalesce(child.prompt, '') AS body,
		coalesce(child.result_summary::text, '') AS body2, coalesce(child.generated_material::text, '') AS body3,
		coalesce(child.error_message, '') AS body4, '' AS format, '' AS checksum, 0::bigint AS version_no,
		child.created_at, child.updated_at`,
}

func contextV2PostgresRequirementJoinExpr(spec contextV2PostgresChildSpec) string {
	if spec.RequirementIDIsText {
		return "r.id::text = " + spec.RequirementExpr
	}
	return "r.id = " + spec.RequirementExpr
}

func (l *ContextV2Logic) contextV2FindPostgresRequirementChildren(ctx context.Context, plan *contextV2SearchPlan, queryText, exactID string, limit int, spec contextV2PostgresChildSpec) ([]contextV2PostgresRow, error) {
	if len(plan.RequirementIDs) == 0 {
		return []contextV2PostgresRow{}, nil
	}
	q := l.svcCtx.DefaultDB.WithContext(ctx).Table(spec.Table).
		Joins("JOIN requirements r ON "+contextV2PostgresRequirementJoinExpr(spec)+" AND r.deleted_at IS NULL").
		Where(spec.Alias+".deleted_at IS NULL AND "+spec.RequirementExpr+" IN ?", plan.RequirementIDs)
	if scoped, allowed := contextV2ApplyPostgresSources(q, plan, spec.ObjectType, spec.IDExpr, spec.RequirementExpr+"::text"); allowed {
		q = scoped
	} else {
		return []contextV2PostgresRow{}, nil
	}
	q = contextV2ApplyPostgresFilters(q, plan, spec.StatusExpr, spec.AssigneeExpr, spec.CreatedExpr)
	q = contextV2ApplyPostgresLookup(q, queryText, exactID, spec.IDExpr, spec.CodeExpr, spec.TitleExpr, spec.SearchExpr, plan.ExactEnabled)
	var rows []contextV2PostgresRow
	err := q.Select(spec.SelectExpr).Order(spec.OrderExpr).Limit(limit).Scan(&rows).Error
	return rows, err
}

const contextV2DocumentRequirementExpr = `coalesce(
	CASE WHEN upper(d.biz_type) = 'REQUIREMENT' THEN d.biz_id::text END,
	(SELECT rp.requirement_id::text FROM requirement_phases rp WHERE upper(d.biz_type) IN ('REQUIREMENT_PHASE','PHASE') AND rp.id::text = d.biz_id::text AND rp.deleted_at IS NULL LIMIT 1),
	(SELECT rn.requirement_id::text FROM requirement_nodes rn WHERE upper(d.biz_type) IN ('REQUIREMENT_NODE','NODE') AND rn.id::text = d.biz_id::text AND rn.deleted_at IS NULL LIMIT 1),
	(SELECT wi.requirement_id::text FROM work_items wi WHERE upper(d.biz_type) = 'WORK_ITEM' AND wi.id::text = d.biz_id::text AND wi.deleted_at IS NULL LIMIT 1),
	(SELECT rt.requirement_id::text FROM requirement_tasks rt WHERE upper(d.biz_type) IN ('REQUIREMENT_TASK','TASK') AND rt.id::text = d.biz_id::text AND rt.deleted_at IS NULL LIMIT 1),
	(SELECT ra.requirement_id::text FROM requirement_assets ra WHERE ra.document_id = d.id AND ra.is_latest = true AND ra.deleted_at IS NULL ORDER BY ra.updated_at DESC LIMIT 1), '')`

func (l *ContextV2Logic) contextV2FindPostgresDocuments(ctx context.Context, plan *contextV2SearchPlan, queryText, exactID string, limit int) ([]contextV2PostgresRow, error) {
	q := l.svcCtx.DefaultDB.WithContext(ctx).Table("documents AS d").
		Where("d.deleted_at IS NULL").
		Where(`NOT EXISTS (
			SELECT 1 FROM documents d_newer
			WHERE d_newer.doc_key = d.doc_key AND d_newer.version_no > d.version_no
		)`).
		Where("upper(d.format) IN ?", []string{"MARKDOWN", "MD", "TEXT", "TXT", "PLAIN_TEXT", "JSON"})
	visibility, args, err := l.contextV2DocumentVisibility(plan)
	if err != nil {
		return nil, err
	}
	if visibility == "" {
		return []contextV2PostgresRow{}, nil
	}
	q = q.Where(visibility, args...)
	if scoped, allowed := contextV2ApplyPostgresSources(q, plan, "document", "d.doc_key", contextV2DocumentRequirementExpr); allowed {
		q = scoped
	} else {
		return []contextV2PostgresRow{}, nil
	}
	q = contextV2ApplyPostgresFilters(q, plan, "", "", "d.created_at")
	const searchExpr = `(coalesce(d.doc_key, '') || ' ' || coalesce(d.title, '') || ' ' || coalesce(d.summary, '') || ' ' || coalesce(d.plain_text, '') || ' ' || coalesce(d.content::text, ''))`
	q = contextV2ApplyPostgresLookup(q, queryText, exactID, "d.doc_key", "d.doc_key", "d.title", searchExpr, plan.ExactEnabled)
	var rows []contextV2PostgresRow
	selectExpr := fmt.Sprintf(`'document' AS object_type, d.doc_key AS object_id, %s AS requirement_id,
		'' AS project_id, coalesce(d.title, '') AS title, coalesce(d.title, '') AS path_text,
		coalesce(d.doc_key, '') AS code, '' AS status, coalesce(d.doc_type, '') AS kind, '' AS priority,
		coalesce(d.author_user_id::text, '') AS assignee_id, coalesce(d.plain_text, '') AS body,
		coalesce(d.content::text, '') AS body2, coalesce(d.summary, '') AS body3, '' AS body4,
		coalesce(d.format, '') AS format, coalesce(d.checksum, '') AS checksum, d.version_no,
		d.created_at, d.updated_at`, contextV2DocumentRequirementExpr)
	err = q.Select(selectExpr).Order("d.updated_at DESC, d.doc_key ASC").Limit(limit).Scan(&rows).Error
	return rows, err
}

func (l *ContextV2Logic) contextV2DocumentVisibility(plan *contextV2SearchPlan) (string, []any, error) {
	clauses := make([]string, 0, 4)
	args := make([]any, 0, 8)
	if len(plan.RequirementIDs) > 0 {
		clauses = append(clauses, contextV2DocumentRequirementExpr+" IN ?")
		args = append(args, plan.RequirementIDs)
	}
	projectCondition := "TRUE"
	projectArgs := []any{}
	bugCondition := "TRUE"
	bugArgs := []any{}
	if !IsAdminFromCtx(l.ctx) {
		v1 := NewContextV1Logic(l.ctx, l.svcCtx)
		condition, conditionArgs, err := v1.contextV1ProjectReadableCondition()
		if err != nil {
			return "", nil, err
		}
		projectCondition = strings.ReplaceAll(condition, "p.", "p_doc.")
		projectArgs = conditionArgs
		condition, conditionArgs, err = v1.contextV1BugReadableCondition()
		if err != nil {
			return "", nil, err
		}
		bugCondition = strings.ReplaceAll(condition, "b.", "b_doc.")
		bugArgs = conditionArgs
	}
	projectScope, projectScopeArgs, projectAllowed := contextV2DocumentProjectScope(plan)
	if projectAllowed {
		clauses = append(clauses, `(upper(d.biz_type) = 'PROJECT' AND EXISTS (
			SELECT 1 FROM projects p_doc
			WHERE p_doc.id::text = d.biz_id::text AND p_doc.deleted_at IS NULL
			AND `+projectCondition+` AND `+projectScope+`
		))`)
		args = append(args, projectArgs...)
		args = append(args, projectScopeArgs...)
	}
	bugScope, bugScopeArgs, bugAllowed := contextV2DocumentBugScope(plan)
	if bugAllowed {
		clauses = append(clauses, `(upper(d.biz_type) = 'BUG' AND EXISTS (
			SELECT 1 FROM bugs b_doc
			LEFT JOIN requirements r_doc ON r_doc.id = b_doc.requirement_id AND r_doc.deleted_at IS NULL
			LEFT JOIN projects p_doc_bug ON p_doc_bug.id = coalesce(b_doc.project_id, r_doc.project_id) AND p_doc_bug.deleted_at IS NULL
			WHERE b_doc.id::text = d.biz_id::text AND b_doc.deleted_at IS NULL
			AND `+bugCondition+` AND `+bugScope+`
		))`)
		args = append(args, bugArgs...)
		args = append(args, bugScopeArgs...)
	}
	return strings.Join(clauses, " OR "), args, nil
}

func contextV2DocumentProjectScope(plan *contextV2SearchPlan) (string, []any, bool) {
	scope := plan.Request.Scope
	switch scope.ObjectType {
	case "workspace":
		return "TRUE", nil, true
	case "business":
		return `(p_doc.business_id = ? OR EXISTS (
			SELECT 1 FROM project_business pb_doc WHERE pb_doc.project_id = p_doc.id AND pb_doc.business_id = ?
		))`, []any{scope.ObjectID, scope.ObjectID}, true
	case "space":
		return "p_doc.space_id = ?", []any{scope.ObjectID}, true
	case "project":
		return "p_doc.id = ?", []any{scope.ObjectID}, true
	default:
		if len(plan.RequirementIDs) == 0 {
			return "", nil, false
		}
		return `EXISTS (SELECT 1 FROM requirements r_doc_scope
			WHERE r_doc_scope.project_id = p_doc.id AND r_doc_scope.id IN ? AND r_doc_scope.deleted_at IS NULL)`, []any{plan.RequirementIDs}, true
	}
}

func contextV2DocumentBugScope(plan *contextV2SearchPlan) (string, []any, bool) {
	scope := plan.Request.Scope
	switch scope.ObjectType {
	case "workspace":
		return "TRUE", nil, true
	case "business":
		return `(b_doc.primary_business_id = ?
			OR EXISTS (SELECT 1 FROM bug_business bb_doc WHERE bb_doc.bug_id = b_doc.id AND bb_doc.business_id = ?)
			OR r_doc.business_id = ? OR p_doc_bug.business_id = ?)`, []any{scope.ObjectID, scope.ObjectID, scope.ObjectID, scope.ObjectID}, true
	case "space":
		return "p_doc_bug.space_id = ?", []any{scope.ObjectID}, true
	case "project":
		return "(b_doc.project_id = ? OR r_doc.project_id = ?)", []any{scope.ObjectID, scope.ObjectID}, true
	case "bug":
		return "b_doc.id = ?", []any{scope.ObjectID}, true
	default:
		if len(plan.RequirementIDs) == 0 {
			return "", nil, false
		}
		return "b_doc.requirement_id IN ?", []any{plan.RequirementIDs}, true
	}
}

func (l *ContextV2Logic) contextV2FindPostgresComments(ctx context.Context, plan *contextV2SearchPlan, queryText, exactID string, limit int) ([]contextV2PostgresRow, error) {
	if len(plan.RequirementIDs) == 0 {
		return []contextV2PostgresRow{}, nil
	}
	q := l.svcCtx.DefaultDB.WithContext(ctx).Table("requirement_comments AS c").
		Joins("JOIN requirements r ON r.id = c.entity_id AND c.entity_type = 'requirement' AND r.deleted_at IS NULL").
		Where("c.deleted_at IS NULL AND c.entity_id IN ?", plan.RequirementIDs)
	if scoped, allowed := contextV2ApplyPostgresSources(q, plan, "comment", "c.id::text", "c.entity_id::text"); allowed {
		q = scoped
	} else {
		return []contextV2PostgresRow{}, nil
	}
	q = contextV2ApplyPostgresFilters(q, plan, "", "", "c.created_at")
	q = contextV2ApplyPostgresLookup(q, queryText, exactID, "c.id::text", "c.id::text", "c.id::text", "coalesce(c.content, '')", plan.ExactEnabled)
	var rows []contextV2PostgresRow
	err := q.Select(`'comment' AS object_type, c.id::text AS object_id, c.entity_id::text AS requirement_id,
		coalesce(r.project_id::text, '') AS project_id, 'Comment ' || c.id::text AS title,
		concat_ws(' / ', nullif(r.title, ''), 'Comment ' || c.id::text) AS path_text,
		c.id::text AS code, '' AS status, '' AS kind, '' AS priority, '' AS assignee_id,
		coalesce(c.content, '') AS body, '' AS body2, '' AS body3, '' AS body4,
		'' AS format, '' AS checksum, 0::bigint AS version_no, c.created_at, c.updated_at`).
		Order("c.updated_at DESC, c.id ASC").Limit(limit).Scan(&rows).Error
	return rows, err
}

func contextV2ApplyPostgresFilters(q *gorm.DB, plan *contextV2SearchPlan, statusExpr, assigneeExpr, createdExpr string) *gorm.DB {
	if statusExpr != "" && len(plan.Request.Statuses) > 0 {
		q = q.Where("lower("+statusExpr+") IN ?", plan.Request.Statuses)
	}
	if assigneeExpr != "" && plan.Request.Assignee != "" {
		q = q.Where(assigneeExpr+" = ?", plan.AssigneeID)
	}
	if createdExpr != "" && plan.Request.CreatedAtFrom != nil {
		q = q.Where(createdExpr+" >= ?", *plan.Request.CreatedAtFrom)
	}
	if createdExpr != "" && plan.Request.CreatedAtTo != nil {
		q = q.Where(createdExpr+" < ?", *plan.Request.CreatedAtTo)
	}
	return q
}

func contextV2ApplyPostgresSources(q *gorm.DB, plan *contextV2SearchPlan, objectType, idExpr, requirementExpr string) (*gorm.DB, bool) {
	if plan == nil || plan.Request == nil || len(plan.Request.Sources) == 0 {
		return q, true
	}
	ids := make([]string, 0, len(plan.Request.Sources))
	requirementIDs := make([]string, 0, len(plan.Request.Sources))
	for _, source := range plan.Request.Sources {
		if source.ObjectType == objectType {
			ids = append(ids, source.ObjectID)
		} else if requirementExpr != "" && source.ObjectType == "requirement" {
			if _, readable := plan.RequirementSet[source.ObjectID]; readable {
				requirementIDs = append(requirementIDs, source.ObjectID)
			}
		}
	}
	clauses := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if len(ids) > 0 {
		clauses = append(clauses, idExpr+" IN ?")
		args = append(args, ids)
	}
	if len(requirementIDs) > 0 {
		clauses = append(clauses, requirementExpr+" IN ?")
		args = append(args, requirementIDs)
	}
	if len(clauses) == 0 {
		return q, false
	}
	return q.Where("("+strings.Join(clauses, " OR ")+")", args...), true
}

func contextV2ApplyPostgresLookup(q *gorm.DB, queryText, exactID, idExpr, codeExpr, titleExpr, searchExpr string, exactEnabled bool) *gorm.DB {
	if exactID = strings.TrimSpace(exactID); exactID != "" {
		return q.Where(idExpr+" = ?", exactID)
	}
	queryText = strings.TrimSpace(queryText)
	if queryText == "" {
		return q
	}
	if contextV2EffectiveQueryLength(queryText) < 3 {
		prefix := modelEscapeILIKE(queryText) + "%"
		return q.Where("(lower(trim("+idExpr+")) = lower(trim(?)) OR lower(trim("+codeExpr+")) = lower(trim(?)) OR "+titleExpr+" ILIKE ? ESCAPE '~')", queryText, queryText, prefix)
	}
	needles := contextV2PostgresSearchNeedles(queryText, exactEnabled)
	parts := make([]string, 0, len(needles))
	args := make([]any, 0, len(needles))
	for _, needle := range needles {
		parts = append(parts, searchExpr+" ILIKE ? ESCAPE '~'")
		args = append(args, "%"+modelEscapeILIKE(needle)+"%")
	}
	return q.Where("("+strings.Join(parts, " OR ")+")", args...)
}

func contextV2PostgresSearchNeedles(query string, exactEnabled bool) []string {
	if exact, hard := contextsearch.ExactQuery(query); exactEnabled && hard {
		return []string{exact}
	}
	result := []string{strings.TrimSpace(query)}
	seen := map[string]struct{}{strings.ToLower(strings.TrimSpace(query)): {}}
	terms := strings.Fields(contextsearch.Tokenizer{}.Terms(query))
	sort.SliceStable(terms, func(i, j int) bool { return utf8.RuneCountInString(terms[i]) > utf8.RuneCountInString(terms[j]) })
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if contextV2EffectiveQueryLength(term) < 2 {
			continue
		}
		key := strings.ToLower(term)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, term)
		if len(result) == 6 {
			break
		}
	}
	return result
}

func contextV2EffectiveQueryLength(value string) int {
	count := 0
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			count++
		}
	}
	return count
}

func (row contextV2PostgresRow) revision() string {
	if row.ObjectType == "document" {
		return fmt.Sprintf("%d:%s:%s", row.VersionNo, strings.TrimSpace(row.Checksum), row.UpdatedAt.UTC().Format(time.RFC3339Nano))
	}
	return row.UpdatedAt.UTC().Format(time.RFC3339Nano)
}

func (row contextV2PostgresRow) render() (string, bool) {
	title := strings.TrimSpace(row.Title)
	if title == "" {
		return "", false
	}
	metadata := make([][2]string, 0, 4)
	if row.Code != "" {
		metadata = append(metadata, [2]string{"Code", row.Code})
	}
	if row.Status != "" {
		metadata = append(metadata, [2]string{"Status", row.Status})
	}
	if row.Kind != "" {
		metadata = append(metadata, [2]string{"Type", row.Kind})
	}
	if row.Priority != "" {
		metadata = append(metadata, [2]string{"Priority", row.Priority})
	}
	var body string
	switch row.ObjectType {
	case "project":
		body = contextV2JoinSections([2]string{"Description", row.Body}, [2]string{"Background", row.Body2}, [2]string{"Goals", row.Body3}, [2]string{"Scope", row.Body4})
	case "requirement":
		body = contextV2JoinSections(
			[2]string{"Description", row.Body},
			[2]string{"Summary", row.Body2},
			[2]string{"Termination reason", row.Body3},
		)
	case "bug":
		body = contextV2JoinSections([2]string{"Description", row.Body}, [2]string{"Expected result", row.Body2}, [2]string{"Actual result", row.Body3}, [2]string{"Resolution", row.Body4})
	case "phase":
		body = strings.TrimSpace(row.Body)
	case "node":
		body = contextV2JoinSections([2]string{"Description", row.Body}, [2]string{"Input context", row.Body2}, [2]string{"Output summary", row.Body3})
	case "work_item":
		body = strings.TrimSpace(row.Body)
	case "requirement_task":
		body = contextV2JoinSections([2]string{"Prompt", row.Body}, [2]string{"Result summary", row.Body2}, [2]string{"Generated material", row.Body3}, [2]string{"Error", row.Body4})
	case "document":
		content, ok := contextV1InlineDocumentContent(row.Format, sql.NullString{String: row.Body, Valid: strings.TrimSpace(row.Body) != ""}, row.Body2)
		if !ok {
			return "", false
		}
		return content, true
	case "comment":
		return strings.TrimSpace(row.Body), strings.TrimSpace(row.Body) != ""
	default:
		return "", false
	}
	if strings.TrimSpace(body) == "" {
		return "", false
	}
	content := contextV1Markdown(title, metadata, body)
	return content, strings.TrimSpace(content) != ""
}

func contextV2JoinSections(sections ...[2]string) string {
	parts := make([]string, 0, len(sections))
	for _, section := range sections {
		if value := strings.TrimSpace(section[1]); value != "" {
			parts = append(parts, "## "+section[0]+"\n\n"+value)
		}
	}
	return strings.Join(parts, "\n\n")
}
