package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
)

const metricsDirectParentBusinessIDPrefix = "__DIRECT_PARENT__:"

type metricsThroughputDTO struct {
	Created   int64 `json:"created"`
	Completed int64 `json:"completed"`
}

type metricsThroughputBusinessDTO struct {
	BusinessID       string `json:"businessId"`
	BusinessName     string `json:"businessName"`
	ParentBusinessID string `json:"parentBusinessId,omitempty"`
	Created          int64  `json:"created"`
	Completed        int64  `json:"completed"`
}

type metricsPlatformUsageResp struct {
	Filter            metricsFilterDTO               `json:"filter"`
	ActiveUsers       int64                          `json:"activeUsers"`
	ActivityAvailable bool                           `json:"activityAvailable"`
	ActivityNote      string                         `json:"activityNote"`
	Total             metricsThroughputDTO           `json:"total"`
	ByParentBusiness  []metricsThroughputBusinessDTO `json:"byParentBusiness"`
	ByBusiness        []metricsThroughputBusinessDTO `json:"byBusiness"`
}

type metricsThroughputAggRow struct {
	Level            string
	BusinessID       string
	BusinessName     string
	ParentBusinessID string
	Created          int64
	Completed        int64
}

// Aggregate counts and their drill-downs share the same independent event cohorts.
// Only ownership/project/space constrain the requirement set; status and outlier
// controls belong to delivery-cycle samples and do not constrain throughput.
func metricsPlatformRequirementEventsCTE(f metricsFilter) (string, []any) {
	baseFilter := f
	// This metric places inactive ownership in the unassigned bucket as well.
	// Resolve that selection against the same visible directory used below.
	if f.BusinessID == metricsUnassignedBusinessID || strings.HasPrefix(f.BusinessID, metricsDirectParentBusinessIDPrefix) {
		baseFilter.BusinessID = ""
	}
	where, args := baseFilter.baseWhere(1)
	createdConditions := []string{"true"}
	completedConditions := []string{"r.status = 'DONE'", "r.completed_at is not null"}
	for _, boundary := range []struct {
		value    *time.Time
		operator string
	}{
		{f.From, ">="}, {f.To, "<"},
	} {
		if boundary.value == nil {
			continue
		}
		placeholder := pgPlaceholder(len(args) + 1)
		createdConditions = append(createdConditions, "r.created_at "+boundary.operator+" "+placeholder)
		completedConditions = append(completedConditions, "r.completed_at "+boundary.operator+" "+placeholder)
		args = append(args, *boundary.value)
	}
	ownerCondition := ""
	if f.BusinessID == metricsUnassignedBusinessID {
		ownerCondition = "where owner.id is null"
	} else if strings.HasPrefix(f.BusinessID, metricsDirectParentBusinessIDPrefix) {
		placeholder := pgPlaceholder(len(args) + 1)
		args = append(args, strings.TrimPrefix(f.BusinessID, metricsDirectParentBusinessIDPrefix))
		ownerCondition = "where owner.parent_id is null and owner.id::text = " + placeholder
	}
	query := `with scoped_requirements as (
		select distinct on (r.id) r.id, r.created_at, r.completed_at, r.status,
			coalesce(r.lead_business_id, owner_project.lead_business_id) as owner_business_id
		from requirements r
		left join projects owner_project on owner_project.id = r.project_id
		where ` + where + `
	), visible_business as (
		select b.id, b.name, b.parent_id
		from business b
		left join business parent on parent.id = b.parent_id
		where b.deleted_at is null and b.status = 'ACTIVE'
			and (b.parent_id is null or (parent.deleted_at is null and parent.status = 'ACTIVE'))
			and ` + metricsBusinessAllowedSQL("b.id::text") + `
	), requirement_events as (
		select r.id, r.created_at, r.completed_at, r.status,
			(` + strings.Join(createdConditions, " and ") + `) as created,
			(` + strings.Join(completedConditions, " and ") + `) as completed,
			coalesce(parent.id, owner.id)::text as parent_business_id,
			coalesce(parent.name, owner.name) as parent_business_name,
			owner.id::text as business_id, owner.name as business_name, owner.parent_id
		from scoped_requirements r
		left join visible_business owner on owner.id = r.owner_business_id
		left join visible_business parent on parent.id = owner.parent_id
		` + ownerCondition + `
	)`
	return query, args
}

func metricsPlatformThroughputQuery(f metricsFilter) (string, []any) {
	query, args := metricsPlatformRequirementEventsCTE(f)
	directoryCondition := "true"
	if f.BusinessID != "" {
		placeholder := pgPlaceholder(len(args) + 1)
		args = append(args, f.BusinessID)
		directoryCondition = `(directory.id::text = ` + placeholder + ` or directory.parent_id::text = ` + placeholder + `
			or directory.id = (select scope.parent_id from business scope where scope.id::text = ` + placeholder + ` and scope.deleted_at is null))`
	}
	if f.SpaceID != "" {
		placeholder := pgPlaceholder(len(args) + 1)
		args = append(args, f.SpaceID)
		directoryCondition += ` and exists (
			select 1 from space_business directory_space
			join business linked_business on linked_business.id = directory_space.business_id and linked_business.deleted_at is null
			where directory_space.deleted_at is null and directory_space.space_id = ` + placeholder + `
				and (linked_business.id = directory.id or linked_business.id = directory.parent_id or linked_business.parent_id = directory.id)
		)`
	}
	unassignedDirectoryCondition := "true"
	if f.BusinessID != "" && f.BusinessID != metricsUnassignedBusinessID || f.SpaceID == metricsExcludedTestSpaceID {
		unassignedDirectoryCondition = "false"
	}
	query += `, business_events as (
		select id, 'parent' as level,
			coalesce(parent_business_id, '` + metricsUnassignedBusinessID + `') as business_id,
			coalesce(parent_business_name, '未归属') as business_name,
			'' as parent_business_id, created, completed
		from requirement_events where created or completed
		union all
		select id, 'child' as level,
			case when business_id is null then '` + metricsUnassignedBusinessID + `'
				when parent_id is null then '` + metricsDirectParentBusinessIDPrefix + `' || business_id
				else business_id end as business_id,
			case when business_id is null then '未归属'
				when parent_id is null then business_name || '（直接归属一级）'
				else business_name end as business_name,
			coalesce(parent_business_id, '') as parent_business_id, created, completed
		from requirement_events where created or completed
	), business_catalog as (
		select case when directory.parent_id is null then 'parent' else 'child' end as level,
			directory.id::text as business_id, directory.name as business_name,
			coalesce(directory.parent_id::text, '') as parent_business_id
		from visible_business directory where ` + directoryCondition + `
		union
		select level, business_id, business_name, parent_business_id from business_events
		union
		select 'parent', '` + metricsUnassignedBusinessID + `', '未归属', '' where ` + unassignedDirectoryCondition + `
		union
		select 'child', '` + metricsUnassignedBusinessID + `', '未归属', '' where ` + unassignedDirectoryCondition + `
	), aggregate_rows as (
		select 'total' as level, '' as business_id, '' as business_name, '' as parent_business_id,
			count(distinct id) filter (where created) as created,
			count(distinct id) filter (where completed) as completed
		from requirement_events
		union all
		select catalog.level, catalog.business_id, catalog.business_name, catalog.parent_business_id,
			count(distinct events.id) filter (where events.created) as created,
			count(distinct events.id) filter (where events.completed) as completed
		from business_catalog catalog
		left join business_events events on events.level = catalog.level and events.business_id = catalog.business_id
		group by catalog.level, catalog.business_id, catalog.business_name, catalog.parent_business_id
	)
	select * from aggregate_rows
	order by case level when 'total' then 0 when 'parent' then 1 else 2 end, business_name, business_id`
	return query, args
}

func metricsPlatformUsageFromRows(f metricsFilter, rows []metricsThroughputAggRow) metricsPlatformUsageResp {
	resp := metricsPlatformUsageResp{Filter: f.echo(), ByParentBusiness: []metricsThroughputBusinessDTO{}, ByBusiness: []metricsThroughputBusinessDTO{}}
	for _, row := range rows {
		business := metricsThroughputBusinessDTO{
			BusinessID: row.BusinessID, BusinessName: row.BusinessName, ParentBusinessID: row.ParentBusinessID,
			Created: row.Created, Completed: row.Completed,
		}
		switch row.Level {
		case "total":
			resp.Total = metricsThroughputDTO{Created: row.Created, Completed: row.Completed}
		case "parent":
			resp.ByParentBusiness = append(resp.ByParentBusiness, business)
		case "child":
			resp.ByBusiness = append(resp.ByBusiness, business)
		}
	}
	return resp
}

func loadMetricsPlatformThroughput(ctx context.Context, db *gorm.DB, f metricsFilter) (metricsPlatformUsageResp, error) {
	query, args := metricsPlatformThroughputQuery(f)
	var rows []metricsThroughputAggRow
	if err := db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return metricsPlatformUsageResp{}, err
	}
	return metricsPlatformUsageFromRows(f, rows), nil
}

func GetMetricsPlatformUsageHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		if !svcCtx.Config.Auth.DisableMiddleware {
			userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
			if svcCtx.RoleAssignmentsModel == nil {
				writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
				return
			}
			isAdmin, err := svcCtx.RoleAssignmentsModel.IsSystemAdmin(r.Context(), userID)
			if err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			if !isAdmin {
				writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
				return
			}
		}
		filter := parseMetricsFilter(r)
		resp, err := loadMetricsPlatformThroughput(r.Context(), svcCtx.DefaultDB, filter)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		resp.ActiveUsers, resp.ActivityAvailable, resp.ActivityNote, err = countMetricsActiveUsers(r.Context(), svcCtx, filter)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
