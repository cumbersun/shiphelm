package logic

import (
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
)

type AgentWorkloadResourceFilter struct {
	Statuses      []string `json:"statuses,omitempty"`
	WorkItemTypes []string `json:"work_item_types,omitempty"`
}
type AgentWorkloadRange struct {
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}
type AgentWorkloadRequest struct {
	GroupFilters       map[string]*string                     `json:"group_filters,omitempty"`
	DateRanges         map[string]AgentWorkloadRange          `json:"date_ranges,omitempty"`
	ResourceTypes      []string                               `json:"resource_types,omitempty"`
	SpaceID            string                                 `json:"space_id,omitempty"`
	SpaceIDs           []string                               `json:"space_ids,omitempty"`
	AllVisibleSpaces   bool                                   `json:"all_visible_spaces,omitempty"`
	AssigneeUserID     string                                 `json:"assignee_user_id,omitempty"`
	LeadBusinessID     string                                 `json:"lead_business_id,omitempty"`
	IterationID        string                                 `json:"iteration_id,omitempty"`
	Keyword            string                                 `json:"keyword,omitempty"`
	ResourceFilters    map[string]AgentWorkloadResourceFilter `json:"resource_filters,omitempty"`
	Mode               string                                 `json:"mode,omitempty"`
	DescribeStatistics bool                                   `json:"describe_statistics,omitempty"`
	GroupBy            []string                               `json:"group_by,omitempty"`
	Cohort             string                                 `json:"cohort,omitempty"`
	From               string                                 `json:"from,omitempty"`
	To                 string                                 `json:"to,omitempty"`
	Risk               string                                 `json:"risk,omitempty"`
	AgeBucket          string                                 `json:"age_bucket,omitempty"`
	OverdueBucket      string                                 `json:"overdue_bucket,omitempty"`
	Trend              *AgentMissionTrend                     `json:"trend,omitempty"`
	Limit              int                                    `json:"limit,omitempty"`
	Cursor             string                                 `json:"cursor,omitempty"`
}

var workloadDimensions = map[string]string{"entity_type": "entity_type", "status": "status", "state": "state", "priority": "priority", "assignee_user": "assignee_user_id", "lead_business": "lead_business_id", "iteration": "iteration_id", "work_item_type": "work_item_type", "created_by": "created_by"}

func normalizeAgentWorkload(r *AgentWorkloadRequest) error {
	bad := func(s string) error { return fmt.Errorf("%w: %s", ErrAgentValidation, s) }
	if r == nil {
		return bad("request required")
	}
	if r.DescribeStatistics {
		copy := *r
		copy.DescribeStatistics = false
		b, _ := json.Marshal(copy)
		if string(b) != "{}" {
			return bad("describe_statistics must be used alone")
		}
	}
	if len(r.ResourceTypes) == 0 {
		r.ResourceTypes = []string{"mission", "work_item"}
	}
	seen := map[string]bool{}
	for _, k := range r.ResourceTypes {
		if k != "mission" && k != "work_item" || seen[k] {
			return bad("resource_types must be distinct mission/work_item")
		}
		seen[k] = true
	}
	for k, v := range r.ResourceFilters {
		if !seen[k] {
			return bad("filter resource is not selected")
		}
		if k == "mission" && len(v.WorkItemTypes) > 0 {
			return bad("work_item_types applies only to WI")
		}
		if len(v.Statuses) > 30 || len(v.WorkItemTypes) > 30 {
			return bad("at most 30 resource values")
		}
	}
	if r.Mode == "" {
		r.Mode = "summary"
	}
	if r.Mode != "summary" && r.Mode != "detail" {
		return bad("invalid mode")
	}
	if r.Mode == "summary" && r.Cursor != "" {
		return bad("summary does not accept cursor")
	}
	if r.Mode == "detail" && (len(r.GroupBy) > 0 || r.Trend != nil) {
		return bad("detail cannot group or trend")
	}
	if r.Limit == 0 {
		r.Limit = 10
	}
	if r.Limit < 1 || r.Limit > 100 {
		return bad("limit must be 1..100")
	}
	if len(r.GroupBy) > 3 {
		return bad("at most three dimensions")
	}
	dims := map[string]bool{}
	for _, k := range r.GroupBy {
		if workloadDimensions[k] == "" || dims[k] {
			return bad("unknown/duplicate dimension")
		}
		dims[k] = true
	}
	if r.Cohort == "" {
		r.Cohort = "current_set"
	}
	if r.Cohort != "current_set" && r.Cohort != "created_in_period" && r.Cohort != "planned_due_in_period" && r.Cohort != "completed_in_period" {
		return bad("invalid cohort")
	}
	if r.Cohort == "current_set" && (r.From != "" || r.To != "") {
		return bad("dates require an explicit cohort")
	}
	checkRange := func(a, b string) error {
		start, e := time.Parse("2006-01-02", a)
		end, e2 := time.Parse("2006-01-02", b)
		if e != nil || e2 != nil || end.Before(start) || end.Sub(start) > 3660*24*time.Hour {
			return bad("invalid date range; maximum 10 years")
		}
		return nil
	}
	for key, value := range r.GroupFilters {
		if workloadDimensions[key] == "" || value != nil && len(*value) > 1000 {
			return bad("invalid group filter")
		}
	}
	for key, value := range r.DateRanges {
		if key != "created_at" && key != "planned_end_at" && key != "completed_at" {
			return bad("invalid date range field")
		}
		if err := checkRange(value.From, value.To); err != nil {
			return err
		}
	}
	if r.Cohort != "current_set" {
		if err := checkRange(r.From, r.To); err != nil {
			return err
		}
	}
	if r.Trend != nil {
		if r.Trend.Field != "created_at" && r.Trend.Field != "completed_at" && r.Trend.Field != "planned_end_at" {
			return bad("invalid trend field")
		}
		if r.Trend.Bucket != "day" && r.Trend.Bucket != "week" && r.Trend.Bucket != "month" {
			return bad("invalid bucket")
		}
		if err := checkRange(r.Trend.From, r.Trend.To); err != nil {
			return err
		}
	}
	for _, id := range []string{r.AssigneeUserID, r.LeadBusinessID, r.IterationID} {
		if id != "" && !agentMissionUUID(id) {
			return bad("filter IDs must be UUIDs")
		}
	}
	if !agentWorkbenchContains([]string{"", "open", "overdue", "due_today", "due_next_7_days", "unscheduled", "unassigned", "high_priority_open"}, r.Risk) {
		return bad("unknown risk")
	}
	if !agentWorkbenchContains([]string{"", "0_7", "8_30", "31_90", "91_plus", "unknown"}, r.AgeBucket) || !agentWorkbenchContains([]string{"", "1_7", "8_30", "31_plus"}, r.OverdueBucket) {
		return bad("invalid age/overdue bucket")
	}
	if len(r.Keyword) > 1000 {
		return bad("keyword too long")
	}
	return nil
}

// agentWorkloadQueryIDs reuses the official query engine's visibility/filter construction.
func (l *AgentMCPLogic) agentWorkloadQueryIDs(entity string, q *QuerySearchRequest) (*gorm.DB, error) {
	return NewSearchQueryLogic(l.ctx, l.svcCtx).visibleEntityIDs(entity, q)
}
func (l *SearchQueryLogic) visibleEntityIDs(entity string, q *QuerySearchRequest) (*gorm.DB, error) {
	req := *q
	req.Entity = entity
	req.Filter = QueryFilterNode{}
	resource, resourceErr := getQueryResource(entity)
	if resourceErr != nil {
		return nil, ErrAgentValidation
	}
	state := newQueryBuildState(resource)
	state.request = &req
	where, args, err := l.buildDefaultFilterSQL(&req, resource, state)
	if err != nil {
		return nil, err
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(resource.Table + " " + resource.Alias)
	for _, j := range state.joinList() {
		db = db.Joins(j.Type + " JOIN " + j.Table + " " + j.Alias + " ON " + j.On)
	}
	if where != "" {
		db = db.Where(where, args...)
	}
	return db.Select(resource.Alias + ".id"), nil
}
func (l *AgentMCPLogic) workloadCanonical(r *AgentWorkloadRequest, q *QuerySearchRequest) (*gorm.DB, error) {
	var parts []*gorm.DB
	for _, kind := range r.ResourceTypes {
		switch kind {
		case "mission":
			ids, err := l.agentWorkloadQueryIDs("mission", q)
			if err != nil {
				return nil, err
			}
			parts = append(parts, workloadMissionProjection(l.svcCtx.DefaultDB.WithContext(l.ctx).Table("missions m").Where("m.id IN (?)", ids)))
		case "work_item":
			query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("work_items wi").Joins("LEFT JOIN requirements r ON r.id::text=wi.requirement_id AND r.deleted_at IS NULL").Joins("LEFT JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL").Where("wi.deleted_at IS NULL")
			reqScope, err := l.agentWorkloadQueryIDs("requirement", q)
			if err != nil {
				return nil, err
			}

			bugIDs, err := l.agentWorkloadQueryIDs("bug", q)
			if err != nil {
				return nil, err
			}
			// Compute each existing permission scope once. A correlated OR/EXISTS
			// can repeat the Bug permission graph for every candidate work item.
			visibleIDs := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`WITH visible_requirements AS MATERIALIZED (?), visible_bugs AS MATERIALIZED (?)
 SELECT candidate.id FROM work_items candidate
 JOIN visible_requirements visible ON candidate.requirement_id=visible.id::text
 WHERE candidate.deleted_at IS NULL
 UNION
 SELECT bw.work_item_id FROM bug_work_items bw JOIN visible_bugs visible ON visible.id=bw.bug_id`, reqScope, bugIDs)
			query = query.Where("wi.id IN (?)", visibleIDs)
			// Keep the outer canonical materialization for stable bucket/cursor
			// plans, but apply this native WI predicate before projecting all rows.
			if r.AssigneeUserID != "" {
				query = query.Where("wi.assignee_user_id = ?", r.AssigneeUserID)
			}
			// All three fallbacks select the same first non-deleted Bug by ID.
			// Resolve that row in one set-based pass rather than three correlated
			// scans with UUID-to-text comparisons that cannot use native keys.
			bugOrigins := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bug_work_items bw").
				Joins("JOIN bugs b ON b.id=bw.bug_id AND b.deleted_at IS NULL").
				Select("DISTINCT ON (bw.work_item_id) bw.work_item_id,b.space_id::text AS space_id,b.primary_business_id::text AS lead_business_id,b.iteration_id::text AS iteration_id").
				Order("bw.work_item_id,b.id")
			query = query.Joins("LEFT JOIN (?) bug_origin ON bug_origin.work_item_id=wi.id", bugOrigins)
			query = query.Select(`'work_item'::text AS entity_type,wi.id::text AS id,wi.work_item_no::text AS entity_no,
 COALESCE(p.space_id::text,bug_origin.space_id) AS space_id,
 wi.title,wi.status,COALESCE(NULLIF(wi.extra::jsonb #>> '{agent_fields,priority}',''),r.priority) AS priority,wi.created_at,wi.started_at,wi.completed_at,wi.updated_at,wi.planned_start_at,wi.planned_end_at,wi.estimate_days::numeric AS estimate_days,wi.assignee_user_id::text AS assignee_user_id,
 COALESCE(r.lead_business_id::text,bug_origin.lead_business_id) AS lead_business_id,
 COALESCE(r.iteration_id::text,bug_origin.iteration_id) AS iteration_id,wi.work_item_type,wi.created_by::text AS created_by`)
			parts = append(parts, query)
		}
	}
	union := l.svcCtx.DefaultDB.Raw("?", parts[0])
	if len(parts) > 1 {
		union = l.svcCtx.DefaultDB.Raw("? UNION ALL ?", parts[0], parts[1])
	}
	projection := agentWorkloadStateProjection(l.svcCtx.DefaultDB.WithContext(l.ctx), union)
	// Resolve visibility before selective buckets, keyset sorting and LIMIT.
	// Otherwise PostgreSQL can choose a selective nested-loop plan that repeats
	// the permission graph per candidate row (observed in live age drill-downs).
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Raw("WITH authorized_tasks AS MATERIALIZED (?) SELECT * FROM authorized_tasks", projection), nil
}
func workloadMissionProjection(base *gorm.DB) *gorm.DB {
	return base.Session(&gorm.Session{}).Select(`'mission'::text AS entity_type,m.id::text AS id,'MIS-'||lpad(m.mission_no::text,greatest(4,length(m.mission_no::text)),'0') AS entity_no,m.space_id::text AS space_id,m.title,m.status,m.priority,m.created_at,m.started_at,m.completed_at,m.updated_at,m.planned_start_at,m.planned_end_at,m.estimate_days::numeric AS estimate_days,` + missionGroupExpressions["assignee_user"] + ` AS assignee_user_id,` + missionGroupExpressions["lead_business"] + ` AS lead_business_id,m.iteration_id::text AS iteration_id,''::text AS work_item_type,m.created_by::text AS created_by`)
}
func agentWorkloadStateProjection(db, projection *gorm.DB) *gorm.DB {
	return db.Table("(?) raw", projection).Select(`raw.*, CASE WHEN status='completed' THEN 'completed' WHEN status IN ('skipped','canceled','cancelled') THEN 'excluded_terminal' WHEN status IN ('pending','in_progress','pending_review','blocked','failed') THEN 'open' ELSE 'unknown' END AS state`)
}
