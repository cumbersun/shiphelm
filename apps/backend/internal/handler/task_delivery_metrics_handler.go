package handler

import (
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic/taskdelivery"
	"gateai_aicp/apps/backend/internal/svc"
)

type taskDeliveryRow struct {
	ID               string     `gorm:"column:id"`
	Title            string     `gorm:"column:title"`
	OwnerID          string     `gorm:"column:owner_id"`
	OwnerName        string     `gorm:"column:owner_name"`
	Role             string     `gorm:"column:role_name"`
	Business         string     `gorm:"column:business_name"`
	BusinessID       string     `gorm:"column:business_id"`
	BusinessParentID string     `gorm:"column:business_parent_id"`
	RequirementID    string     `gorm:"column:requirement_id"`
	RequirementNo    string     `gorm:"column:requirement_no"`
	RequirementTitle string     `gorm:"column:requirement_title"`
	Start            *time.Time `gorm:"column:planned_start_at"`
	Due              *time.Time `gorm:"column:planned_end_at"`
	Done             *time.Time `gorm:"column:completed_at"`
}

func GetTaskDeliveryMetricsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		if !svcCtx.Conf().Auth.DisableMiddleware {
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
		query := r.URL.Query()
		dimension := strings.TrimSpace(query.Get("dimension"))
		if dimension == "" {
			dimension = "person"
		}
		if dimension != "person" && dimension != "role" && dimension != "biz" {
			writeLifecycleError(r, w, http.StatusBadRequest, "维度无效")
			return
		}
		sortKey := strings.TrimSpace(query.Get("sort"))
		if sortKey == "" {
			sortKey = "onTimeRate"
		}
		direction := strings.TrimSpace(query.Get("dir"))
		if direction == "" {
			direction = "asc"
		}
		start, end, ok := taskdelivery.Range(query.Get("range"), time.Now())
		if strings.TrimSpace(query.Get("range")) == "custom" {
			start, end, ok = taskdelivery.CustomRange(query.Get("from"), query.Get("to"))
		}
		if !ok || (direction != "asc" && direction != "desc") || !validTaskDeliverySort(sortKey) {
			writeLifecycleError(r, w, http.StatusBadRequest, "筛选无效")
			return
		}
		excludeSQL, excludeArgs := taskDeliveryTestSpaceExclusion()
		var rows []taskDeliveryRow
		err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(`
			select wi.id::text as id, wi.title,
				coalesce(wi.assignee_user_id::text, '') as owner_id,
				coalesce(u.username, '') as owner_name,
				coalesce(roles.name, '') as role_name,
				coalesce(b.name, '') as business_name,
				coalesce(b.id::text, '') as business_id,
				coalesce(b.parent_id::text, '') as business_parent_id,
				r.id::text as requirement_id,
				coalesce(r.requirement_no, '') as requirement_no,
				coalesce(r.title, '') as requirement_title,
				wi.planned_start_at, wi.planned_end_at, wi.completed_at
			from work_items wi
			join requirements r on r.id::text = wi.requirement_id::text and r.deleted_at is null
			left join users u on u.id::text = wi.assignee_user_id::text and u.deleted_at is null
			left join requirement_nodes rn on rn.id::text = wi.requirement_node_id::text and rn.deleted_at is null
			left join roles on roles.id::text = rn.role_id::text and roles.deleted_at is null
			left join projects owner_project on owner_project.id = r.project_id
			left join business b on b.id = coalesce(r.lead_business_id, owner_project.lead_business_id) and b.deleted_at is null
			where wi.deleted_at is null
				and coalesce(wi.work_item_type, '') <> 'review'
				and wi.created_at >= ? and wi.created_at < ?
				`+excludeSQL+`
		`, append([]any{start, end}, excludeArgs...)...).Scan(&rows).Error
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		tasks := make([]taskdelivery.Task, 0, len(rows))
		for _, row := range rows {
			tasks = append(tasks, taskdelivery.Task{
				ID: row.ID, Title: row.Title, OwnerID: row.OwnerID, OwnerName: row.OwnerName,
				Role: row.Role, Business: row.Business, BusinessID: row.BusinessID, BusinessParentID: row.BusinessParentID,
				RequirementID: row.RequirementID,
				RequirementNo: row.RequirementNo, RequirementTitle: row.RequirementTitle,
				Start: row.Start, Due: row.Due, Done: row.Done,
			})
		}
		tasks = taskdelivery.Filter(tasks, query.Get("q"), strings.Split(query.Get("businessIds"), ","))
		summary, groups := taskdelivery.Aggregate(tasks, dimension, time.Now())
		taskdelivery.SortGroups(groups, sortKey, direction)
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{
			"asOf":      time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02"),
			"range":     defaultTaskDeliveryRange(query.Get("range")),
			"dimension": dimension,
			"summary":   summary,
			"groups":    groups,
		})
	}
}

// 与数据与度量一致：始终排除测试空间下的项目，以及挂在测试空间上的业务线。
func taskDeliveryTestSpaceExclusion() (string, []any) {
	return `
				and not exists (
					select 1 from projects metrics_project
					where metrics_project.id = r.project_id
						and metrics_project.space_id = ?
				)
				and ` + metricsBusinessAllowedSQL("coalesce(r.lead_business_id, owner_project.lead_business_id)::text"),
		[]any{metricsExcludedTestSpaceID}
}

func validTaskDeliverySort(key string) bool {
	switch key {
	case "total", "scheduleRate", "onTimeRate", "overdue", "unscheduled":
		return true
	default:
		return false
	}
}

func defaultTaskDeliveryRange(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "30"
	}
	return value
}
