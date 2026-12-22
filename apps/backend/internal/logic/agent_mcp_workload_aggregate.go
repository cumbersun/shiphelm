package logic

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/gorm"
	"time"
)

func workloadFiltered(db *gorm.DB, r *AgentWorkloadRequest, now time.Time) *gorm.DB {
	q := db.Session(&gorm.Session{})
	for _, f := range []struct{ key, value string }{{"assignee_user_id", r.AssigneeUserID}, {"lead_business_id", r.LeadBusinessID}, {"iteration_id", r.IterationID}} {
		if f.value != "" {
			q = q.Where(f.key+" = ?", f.value)
		}
	}
	for key, value := range r.GroupFilters {
		column := workloadDimensions[key]
		if value == nil {
			q = q.Where(column + " IS NULL")
		} else {
			q = q.Where(column+" = ?", *value)
		}
	}
	for field, rangeValue := range r.DateRanges {
		zone := "Asia/Shanghai"
		if field == "planned_end_at" {
			zone = "UTC"
		}
		q = q.Where("("+field+" AT TIME ZONE '"+zone+"')::date BETWEEN ?::date AND ?::date", rangeValue.From, rangeValue.To)
	}
	if r.Keyword != "" {
		q = q.Where("title ILIKE ? ESCAPE '~'", "%"+modelEscapeILIKE(r.Keyword)+"%")
	}
	for kind, f := range r.ResourceFilters {
		if len(f.Statuses) > 0 {
			q = q.Where("entity_type <> ? OR status IN ?", kind, f.Statuses)
		}
		if len(f.WorkItemTypes) > 0 {
			q = q.Where("entity_type <> ? OR work_item_type IN ?", kind, f.WorkItemTypes)
		}
	}
	if r.Cohort != "current_set" {
		field := map[string]string{"created_in_period": "created_at", "completed_in_period": "completed_at", "planned_due_in_period": "planned_end_at"}[r.Cohort]
		zone := "Asia/Shanghai"
		if field == "planned_end_at" {
			zone = "UTC"
		}
		q = q.Where("("+field+" AT TIME ZONE '"+zone+"')::date BETWEEN ?::date AND ?::date", r.From, r.To)
	}
	today := now.In(missionStatsZone).Format("2006-01-02")
	end := "(planned_end_at AT TIME ZONE 'UTC')::date"
	if r.Risk != "" {
		q = q.Where("state='open'")
	}
	switch r.Risk {
	case "overdue":
		q = q.Where(end+" < ?::date", today)
	case "due_today":
		q = q.Where(end+" = ?::date", today)
	case "due_next_7_days":
		q = q.Where(end+" BETWEEN ?::date AND ?::date", today, now.In(missionStatsZone).AddDate(0, 0, 6).Format("2006-01-02"))
	case "unscheduled":
		q = q.Where("planned_start_at IS NULL OR planned_end_at IS NULL")
	case "unassigned":
		q = q.Where("NULLIF(assignee_user_id,'') IS NULL")
	case "high_priority_open":
		q = q.Where("priority IN ('P0','P1')")
	}
	if r.AgeBucket != "" {
		q = q.Where("state='open'").Where(workloadAgeExpr(today)+" = ?", r.AgeBucket)
	}
	if r.OverdueBucket != "" {
		q = q.Where("state='open' AND "+end+" < ?::date", today).Where(workloadOverdueExpr(today)+" = ?", r.OverdueBucket)
	}
	return q
}
func workloadAgeExpr(today string) string {
	return "CASE WHEN created_at IS NULL OR (created_at AT TIME ZONE 'Asia/Shanghai')::date > DATE '" + today + "' THEN 'unknown' WHEN DATE '" + today + "'-(created_at AT TIME ZONE 'Asia/Shanghai')::date<=7 THEN '0_7' WHEN DATE '" + today + "'-(created_at AT TIME ZONE 'Asia/Shanghai')::date<=30 THEN '8_30' WHEN DATE '" + today + "'-(created_at AT TIME ZONE 'Asia/Shanghai')::date<=90 THEN '31_90' ELSE '91_plus' END"
}
func workloadOverdueExpr(today string) string {
	return "CASE WHEN DATE '" + today + "'-(planned_end_at AT TIME ZONE 'UTC')::date<=7 THEN '1_7' WHEN DATE '" + today + "'-(planned_end_at AT TIME ZONE 'UTC')::date<=30 THEN '8_30' ELSE '31_plus' END"
}
func workloadMetricSQL(today string) (string, []any) {
	end := "(planned_end_at AT TIME ZONE 'UTC')::date"
	return `COUNT(*) AS total,COUNT(*) FILTER(WHERE status='pending') AS pending,COUNT(*) FILTER(WHERE status='in_progress') AS in_progress,COUNT(*) FILTER(WHERE entity_type='mission') AS mission_count,COUNT(*) FILTER(WHERE entity_type='work_item') AS work_item_count,
 COUNT(*) FILTER(WHERE state='completed') AS completed,COUNT(*) FILTER(WHERE state='open') AS open,COUNT(*) FILTER(WHERE state='excluded_terminal') AS excluded_terminal,COUNT(*) FILTER(WHERE state='unknown') AS unknown,
 COUNT(*) FILTER(WHERE state='open' AND priority IN ('P0','P1')) AS high_priority_open,
 COUNT(*) FILTER(WHERE state='open' AND ` + end + ` < ?::date) AS overdue,
 COUNT(*) FILTER(WHERE state='open' AND ` + end + ` = ?::date) AS due_today,
 COUNT(*) FILTER(WHERE state='open' AND ` + end + ` BETWEEN ?::date AND (?::date+6)) AS due_next_7_days,
 COUNT(*) FILTER(WHERE state='open' AND (planned_start_at IS NULL OR planned_end_at IS NULL)) AS unscheduled,
 COUNT(*) FILTER(WHERE state='open' AND NULLIF(assignee_user_id,'') IS NULL) AS unassigned,
 COALESCE(SUM(estimate_days) FILTER(WHERE state='open'),0) AS open_estimate_days,
 COUNT(*) FILTER(WHERE state='open' AND estimate_days IS NULL) AS open_missing_estimate_count,
 COALESCE(SUM(estimate_days) FILTER(WHERE state='completed'),0) AS completed_estimate_days,
 COUNT(*) FILTER(WHERE state='completed' AND estimate_days IS NULL) AS completed_missing_estimate_count,
 COUNT(*) FILTER(WHERE state='completed' AND completed_at IS NOT NULL AND planned_end_at IS NOT NULL) AS on_time_denominator,
 COUNT(*) FILTER(WHERE state='completed' AND (completed_at AT TIME ZONE 'Asia/Shanghai')::date <= ` + end + `) AS on_time_numerator`, []any{today, today, today, today}
}
func workloadRates(cell map[string]any) {
	denominator := missionCount(cell["total"]) - missionCount(cell["excluded_terminal"]) - missionCount(cell["unknown"])
	cell["completion_denominator"] = denominator
	cell["completion_rate"] = nil
	if denominator > 0 {
		cell["completion_rate"] = float64(missionCount(cell["completed"])) / float64(denominator)
	}
	cell["on_time_rate"] = nil
	denom := missionCount(cell["on_time_denominator"])
	if denom > 0 {
		cell["on_time_rate"] = float64(missionCount(cell["on_time_numerator"])) / float64(denom)
	}
	cell["on_time_excluded_count"] = missionCount(cell["completed"]) - denom
}
func (l *AgentMCPLogic) QueryWorkload(input *AgentWorkloadRequest) (map[string]any, error) {
	if err := normalizeAgentWorkload(input); err != nil {
		return nil, err
	}
	r := *input
	if r.DescribeStatistics {
		return map[string]any{"items": []any{}, "statistics": map[string]any{"resource_types": []string{"mission", "work_item"}, "dimensions": workloadDimensions, "cohorts": []string{"current_set", "created_in_period", "planned_due_in_period", "completed_in_period"}, "timezone": "UTC+8", "cycle_percentiles": "unsupported: no complete lifecycle history; current dates do not establish pause/reopen durations", "count_basis": "Distinct (entity_type,id); WI includes review unless explicitly filtered; skipped excluded from completion denominator"}}, nil
	}
	if _, err := GetUserIDFromCtx(l.ctx); err != nil {
		return nil, err
	}
	if _, ok := ctxkey.GetListScope(l.ctx); !ok && !IsAdminFromCtx(l.ctx) {
		return nil, ErrMissionPermissionDenied
	}
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	scope, e := l.normalizeMissionList(&AgentMissionListRequest{SpaceID: r.SpaceID, SpaceIDs: r.SpaceIDs, AllVisibleSpaces: r.AllVisibleSpaces}, now)
	if e != nil {
		return nil, e
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database unavailable")
	}
	out := map[string]any{"items": []any{}, "as_of": now.UTC().Format(time.RFC3339Nano), "timezone": "UTC+8", "scope": missionDrillDown(scope), "count_basis": "Distinct entity_type/id, WI includes review; skipped is excluded_terminal, not completed; estimates are planned effort; on-time uses currently stored dates"}
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		snapshot := *l
		// Read queries only need the transaction DB; do not copy liveConfig's atomic state.
		snapshot.svcCtx = &svc.ServiceContext{DefaultDB: tx}
		canonical, e := snapshot.workloadCanonical(&r, scope)
		if e != nil {
			return e
		}
		base := workloadFiltered(tx.Table("(?) tasks", canonical), &r, now)
		drill := r
		drill.SpaceID = scope.SpaceID
		drill.SpaceIDs = scope.SpaceIDs
		drill.AllVisibleSpaces = scope.SpaceID == "" && len(scope.SpaceIDs) == 0
		drill.Mode = "detail"
		drill.GroupBy = nil
		drill.Trend = nil
		drill.Cursor = ""
		out["down_drill"] = drill
		if r.Mode == "detail" {
			fingerprintReq := r
			fingerprintReq.Cursor = ""
			fingerprintReq.Limit = 0
			raw, _ := json.Marshal([]any{fingerprintReq, scope, l.agentArtifactUploadActor()})
			key := fmt.Sprintf("%x", sha256.Sum256(raw))
			cursor, e := decodeAgentWorkbenchCursor(r.Cursor, key)
			if e != nil {
				return e
			}
			query := base.Session(&gorm.Session{})
			var total int64
			if e := query.Count(&total).Error; e != nil {
				return e
			}
			out["total"] = total
			if cursor.After != "" {
				var position []string
				if json.Unmarshal([]byte(cursor.After), &position) != nil || len(position) != 2 {
					return ErrContextCursorInvalid
				}
				base = base.Where("(entity_type,id) > (?,?)", position[0], position[1])
			}
			rows := []map[string]any{}
			if e := base.Session(&gorm.Session{}).Select("entity_type,id,entity_no,space_id,title,status,state,priority,assignee_user_id,lead_business_id,iteration_id,work_item_type,planned_start_at,planned_end_at,estimate_days,created_at,started_at,completed_at").Order("entity_type,id").Limit(r.Limit + 1).Scan(&rows).Error; e != nil {
				return e
			}
			more := len(rows) > r.Limit
			if more {
				rows = rows[:r.Limit]
				last := rows[len(rows)-1]
				after, _ := json.Marshal([]string{fmt.Sprint(last["entity_type"]), fmt.Sprint(last["id"])})
				out["next_cursor"] = encodeAgentWorkbenchCursor(agentWorkbenchCursor{Fingerprint: key, After: string(after)})
			}
			out["items"], out["has_more"] = rows, more
			return nil
		}
		statistics, e := agentWorkloadStatistics(base, &r, now)
		if e != nil {
			return e
		}
		cells := statistics["summary"]
		summary := cells[0]
		workloadRates(summary)
		out["summary"] = summary
		if len(r.GroupBy) > 0 {
			rows := statistics["groups"]
			labelRows := make([]map[string]any, len(rows))
			for index, row := range rows {
				labelRows[index] = map[string]any{}
				for dimension, key := range r.GroupBy {
					labelRows[index][fmt.Sprintf("dimension_%d", dimension)] = row[workloadDimensions[key]]
				}
			}
			labels, e := snapshot.missionDimensionLabels(r.GroupBy, labelRows)
			if e != nil {
				return e
			}
			for _, row := range rows {
				workloadRates(row)
				dimensions := map[string]any{}
				for _, key := range r.GroupBy {
					value := row[workloadDimensions[key]]
					label := labels[key][fmt.Sprint(value)]
					if value == nil || fmt.Sprint(value) == "" {
						label = "未分配"
					}
					if label == "" {
						label = fmt.Sprint(value)
					}
					dimensions[key] = map[string]any{"value": value, "label": label}
				}
				row["dimensions"] = dimensions
				d := drill
				d.GroupFilters = map[string]*string{}
				for key, v := range drill.GroupFilters {
					d.GroupFilters[key] = v
				}
				for _, key := range r.GroupBy {
					value := row[workloadDimensions[key]]
					if value == nil {
						d.GroupFilters[key] = nil
					} else {
						v := fmt.Sprint(value)
						d.GroupFilters[key] = &v
					}
				}
				row["down_drill"] = d
			}
			out["groups"] = rows
		}
		if r.Trend != nil {
			tr := r.Trend
			rows := statistics["trend"]
			for _, row := range rows {
				workloadRates(row)
				start, err := time.Parse("2006-01-02", fmt.Sprint(row["period"]))
				if err != nil {
					return fmt.Errorf("unexpected trend date: %w", err)
				}
				end := start.AddDate(0, 0, 1)
				if tr.Bucket == "week" {
					end = start.AddDate(0, 0, 7)
				}
				if tr.Bucket == "month" {
					end = start.AddDate(0, 1, 0)
				}
				end = end.AddDate(0, 0, -1)
				from, to := start.Format("2006-01-02"), end.Format("2006-01-02")
				if from < tr.From {
					from = tr.From
				}
				if to > tr.To {
					to = tr.To
				}
				d := drill
				d.DateRanges = map[string]AgentWorkloadRange{}
				for key, v := range drill.DateRanges {
					d.DateRanges[key] = v
				}
				d.DateRanges[tr.Field] = AgentWorkloadRange{From: from, To: to}
				row["down_drill"] = d
			}
			out["trend"] = map[string]any{"field": tr.Field, "bucket": tr.Bucket, "from": tr.From, "to": tr.To, "items": rows, "basis": "Current stored timestamps, not historical state reconstruction"}
		}
		for _, name := range []string{"age_buckets", "overdue_buckets"} {
			rows := statistics[name]
			for _, row := range rows {
				d := drill
				if name == "age_buckets" {
					d.AgeBucket = fmt.Sprint(row["bucket"])
				} else {
					d.OverdueBucket = fmt.Sprint(row["bucket"])
				}
				row["down_drill"] = d
			}
			out[name] = rows
		}
		out["cycle_percentiles"] = map[string]any{"status": "unsupported", "reason": "No complete lifecycle history; current dates do not establish pause/reopen durations"}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return out, err
}
