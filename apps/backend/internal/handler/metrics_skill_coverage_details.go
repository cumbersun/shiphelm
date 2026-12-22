package handler

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"time"
)

type skillCoverageDetailRow struct {
	WorkItemID       string    `json:"workItemId"`
	TaskTitle        string    `json:"taskTitle"`
	RequirementID    string    `json:"requirementId"`
	RequirementNo    string    `json:"requirementNo"`
	RequirementTitle string    `json:"requirementTitle"`
	RequirementURL   string    `json:"requirementUrl"`
	NodeCode         string    `json:"nodeCode"`
	CompletedAt      time.Time `json:"completedAt"`
	Covered          bool      `json:"covered"`
	Runs             int64     `json:"runs"`
	TotalCount       int64     `json:"-"`
}

func skillCoverageDetailsQuery(where, scope string, page metricsPage) string {
	condition := "true"
	if scope == "covered" {
		condition = "coalesce(tc.covered,false)"
	}
	if scope == "uncovered" {
		condition = "not coalesce(tc.covered,false)"
	}
	return skillCoverageTaskCTEs(where) + fmt.Sprintf(`
 select tc.id::text as work_item_id, coalesce(wi.title,'') as task_title,
 tc.requirement_id::text as requirement_id, coalesce(r.requirement_no,'') as requirement_no,
 coalesce(r.title,'') as requirement_title, tc.node_code, tc.completed_at,
 coalesce(tc.covered,false) as covered, tc.runs, count(*) over() as total_count
 from task_counts tc join work_items wi on wi.id=tc.id join requirements r on r.id=tc.requirement_id
 where %s order by tc.completed_at desc, tc.id limit %d offset %d`, condition, page.Limit, page.Offset)
}

func GetSkillCoverageDetailsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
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

		scope := r.URL.Query().Get("scope")
		if scope == "" {
			scope = "all"
		}
		if scope != "all" && scope != "covered" && scope != "uncovered" {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid coverage scope")
			return
		}
		f := parseMetricsFilter(r)
		where, args := f.where(1)
		page := parseMetricsPage(r)
		rows := make([]skillCoverageDetailRow, 0)
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(skillCoverageDetailsQuery(where, scope, page), args...).Scan(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		var total int64
		if len(rows) > 0 {
			total = rows[0].TotalCount
		} else if page.Offset > 0 {
			var first []skillCoverageDetailRow
			if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(skillCoverageDetailsQuery(where, scope, metricsPage{Limit: 1}), args...).Scan(&first).Error; err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			if len(first) > 0 {
				total = first[0].TotalCount
			}
		}
		for i := range rows {
			rows[i].RequirementURL = codriveRequirementURL(rows[i].RequirementID)
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"items": rows, "total": total, "limit": page.Limit, "offset": page.Offset, "hasMore": int64(page.Offset+len(rows)) < total})
	}
}
