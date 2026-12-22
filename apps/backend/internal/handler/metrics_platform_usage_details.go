package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
)

func metricsPlatformThroughputDetailsQuery(f metricsFilter, metric string, page metricsPage) (string, []any) {
	query, args := metricsPlatformRequirementEventsCTE(f)
	eventTime := "created_at"
	if metric == "completed" {
		eventTime = "completed_at"
	}
	query += `, matching_requirements as materialized (
		select * from requirement_events where ` + metric + `
	), total as (
		select count(*) as total_count from matching_requirements
	), paged as (
		select r.id::text as requirement_id, r.requirement_no, r.title,
			coalesce(project.name, '') as project_name,
			coalesce(events.business_name, '未归属') as business_name,
			events.status, events.created_at, events.completed_at,
			events.` + eventTime + ` as event_at
		from matching_requirements events
		join requirements r on r.id = events.id
		left join projects project on project.id = r.project_id
		order by events.` + eventTime + ` desc, events.id
		limit ` + strconv.Itoa(page.Limit) + ` offset ` + strconv.Itoa(page.Offset) + `
	)
	select paged.*, total.total_count
	from total left join paged on true
	order by paged.event_at desc, paged.requirement_id`
	return query, args
}

func loadMetricsPlatformThroughputDetails(ctx context.Context, db *gorm.DB, f metricsFilter, metric string, page metricsPage) (deliveryCycleDetailsResp, error) {
	query, args := metricsPlatformThroughputDetailsQuery(f, metric, page)
	var rows []struct {
		RequirementID *string
		RequirementNo string
		Title         string
		ProjectName   string
		BusinessName  string
		Status        string
		CreatedAt     *time.Time
		CompletedAt   *time.Time
		TotalCount    int64
	}
	if err := db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return deliveryCycleDetailsResp{}, err
	}
	resp := deliveryCycleDetailsResp{
		Configured: true, Source: "codrive", Segment: metric,
		Limit: page.Limit, Offset: page.Offset, Items: []deliveryCycleDetailItemDTO{},
	}
	for _, row := range rows {
		resp.Total = int(row.TotalCount)
		// The total survives a page beyond the end of the cohort via LEFT JOIN.
		if row.RequirementID == nil {
			continue
		}
		resp.Items = append(resp.Items, deliveryCycleDetailItemDTO{
			RequirementID: *row.RequirementID, StoryID: *row.RequirementID,
			StoryKey: row.RequirementNo, StoryName: row.Title,
			StoryURL:    codriveRequirementURL(*row.RequirementID),
			ProjectName: row.ProjectName, BusinessName: row.BusinessName,
			Status: row.Status, Segment: metric,
			CreateAt: formatMetricsOptionalTime(row.CreatedAt), FinishTime: formatMetricsOptionalTime(row.CompletedAt),
		})
	}
	resp.HasMore = resp.Offset+len(resp.Items) < resp.Total
	return resp, nil
}

func GetMetricsPlatformUsageDetailsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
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
		metric := strings.TrimSpace(r.URL.Query().Get("metric"))
		if metric != "created" && metric != "completed" {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid throughput metric")
			return
		}
		resp, err := loadMetricsPlatformThroughputDetails(r.Context(), svcCtx.DefaultDB, parseMetricsFilter(r), metric, parseMetricsPage(r))
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
