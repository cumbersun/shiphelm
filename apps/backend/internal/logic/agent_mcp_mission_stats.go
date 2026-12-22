package logic

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

var missionStatsZone = time.FixedZone("UTC+8", 8*3600)
var missionGroupExpressions = map[string]string{
	"status": "m.status", "priority": "m.priority", "created_by": "m.created_by::text",
	"assignee_user": "(SELECT mm.user_id::text FROM mission_members mm WHERE mm.mission_id=m.id AND mm.deleted_at IS NULL AND mm.member_type='OWNER' ORDER BY mm.created_at,mm.id LIMIT 1)",
	"lead_business": "(SELECT mb.business_id::text FROM mission_business mb WHERE mb.mission_id=m.id AND mb.deleted_at IS NULL AND mb.business_type='LEAD' ORDER BY mb.created_at LIMIT 1)",
	"iteration":     "m.iteration_id::text",
}

func (l *AgentMCPLogic) agentMissionSummary(base *gorm.DB, input *AgentMissionListRequest, now time.Time, query *QuerySearchRequest) (map[string]any, error) {
	raw := workloadMissionProjection(base)
	fresh := base.Session(&gorm.Session{NewDB: true})
	classified := agentWorkloadStateProjection(fresh, raw)
	scoped := fresh.Session(&gorm.Session{NewDB: true}).Table("(?) tasks", classified)
	statistics, err := agentWorkloadStatistics(scoped, &AgentWorkloadRequest{GroupBy: input.GroupBy, Trend: input.Trend}, now)
	if err != nil {
		return nil, err
	}
	summary := statistics["summary"][0]
	workloadRates(summary)
	summary["count_basis"] = "去重独立任务；计划估时不是实际工时/产能；未完成且结束日期早于UTC+8今天才算当前逾期；缺失估时单列，不能视为零投入"
	summary["due_window"] = map[string]string{"from": now.In(missionStatsZone).Format("2006-01-02"), "to": now.In(missionStatsZone).AddDate(0, 0, 6).Format("2006-01-02")}
	summary["down_drill"] = missionDrillDown(query)
	if len(input.GroupBy) > 0 {
		grouped := statistics["groups"]
		for _, row := range grouped {
			for i, key := range input.GroupBy {
				row[fmt.Sprintf("dimension_%d", i)] = row[workloadDimensions[key]]
			}
		}
		labels, err := l.missionDimensionLabels(input.GroupBy, grouped)
		if err != nil {
			return nil, err
		}
		for _, row := range grouped {
			dimensions := map[string]any{}
			for i, key := range input.GroupBy {
				value := row[fmt.Sprintf("dimension_%d", i)]
				label := labels[key][fmt.Sprint(value)]
				if value == nil || fmt.Sprint(value) == "" {
					label = "未分配"
				}
				if label == "" {
					label = fmt.Sprint(value)
				}
				dimensions[key] = map[string]any{"value": value, "label": label}
				delete(row, fmt.Sprintf("dimension_%d", i))
			}
			row["dimensions"] = dimensions
			workloadRates(row)
		}
		summary["group_by"], summary["groups"] = input.GroupBy, grouped
	}
	if tr := input.Trend; tr != nil {
		rows := statistics["trend"]
		for _, row := range rows {
			row["count"] = row["total"]
		}
		summary["trend"] = map[string]any{"field": tr.Field, "bucket": tr.Bucket, "from": tr.From, "to": tr.To, "items": rows, "basis": "当前存储时间；不重建过去某时刻的状态"}
	}
	return summary, nil
}

func missionCount(value any) int64 {
	switch v := value.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	}
	return 0
}
func (l *AgentMCPLogic) missionDimensionLabels(keys []string, rows []map[string]any) (map[string]map[string]string, error) {
	result := map[string]map[string]string{}
	for i, key := range keys {
		labels := map[string]string{}
		ids := []string{}
		seen := map[string]bool{}
		for _, row := range rows {
			value := row[fmt.Sprintf("dimension_%d", i)]
			if value == nil {
				continue
			}
			id := fmt.Sprint(value)
			if key == "status" {
				labels[id] = formatMissionStatusLabel(id)
			} else if key == "priority" {
				labels[id] = id
			} else if !seen[id] && id != "" {
				ids = append(ids, id)
				seen[id] = true
			}
		}
		result[key] = labels
		if len(ids) == 0 {
			continue
		}
		table, column := "", "name"
		switch key {
		case "assignee_user", "created_by":
			table = "users"
			column = "COALESCE(NULLIF(username,''),user_key)"
		case "lead_business":
			table = "business"
		case "iteration":
			table = "iterations"
		default:
			continue
		}
		var values []struct {
			ID    string
			Label string
		}
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).Select("id::text AS id,"+column+" AS label").Where("id::text IN ?", ids).Scan(&values).Error; err != nil {
			return nil, err
		}
		for _, v := range values {
			labels[v.ID] = v.Label
		}
	}
	return result, nil
}
