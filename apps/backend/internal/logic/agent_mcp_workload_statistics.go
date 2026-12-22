package logic

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Reuse the historical requirement statistics pattern: compute the authorized
// task set once. Total, groups, trend and buckets consume the same MATERIALIZED
// set in one statement; never rescan the permission/ownership graph per result.
func agentWorkloadStatistics(base *gorm.DB, r *AgentWorkloadRequest, now time.Time) (map[string][]map[string]any, error) {
	today := now.In(missionStatsZone).Format("2006-01-02")
	metrics, metricArgs := workloadMetricSQL(today)
	branches := []string{}
	args := []any{base}
	add := func(kind, query string, values ...any) {
		branches = append(branches, "SELECT '"+kind+"' AS result_type,to_jsonb(cell)::text AS payload FROM ("+query+") cell")
		args = append(args, values...)
	}
	add("summary", "SELECT "+metrics+" FROM visible_tasks", metricArgs...)
	if len(r.GroupBy) > 0 {
		columns := []string{}
		for _, key := range r.GroupBy {
			columns = append(columns, workloadDimensions[key])
		}
		group := strings.Join(columns, ",")
		add("groups", "SELECT "+group+","+metrics+" FROM visible_tasks GROUP BY "+group+" ORDER BY "+group+" LIMIT 1001", metricArgs...)
	}
	if tr := r.Trend; tr != nil {
		zone := "Asia/Shanghai"
		if tr.Field == "planned_end_at" {
			zone = "UTC"
		}
		period := fmt.Sprintf("date_trunc('%s',%s AT TIME ZONE '%s')::date", tr.Bucket, tr.Field, zone)
		values := append(append([]any{}, metricArgs...), tr.From, tr.To)
		add("trend", "SELECT "+period+" AS period,"+metrics+" FROM visible_tasks WHERE ("+tr.Field+" AT TIME ZONE '"+zone+"')::date BETWEEN ?::date AND ?::date GROUP BY "+period+" ORDER BY "+period+" LIMIT 1001", values...)
	}
	for _, bucket := range []struct{ name, expr, condition string }{{"age_buckets", workloadAgeExpr(today), "state='open'"}, {"overdue_buckets", workloadOverdueExpr(today), "state='open' AND (planned_end_at AT TIME ZONE 'UTC')::date < DATE '" + today + "'"}} {
		add(bucket.name, "SELECT "+bucket.expr+" AS bucket,COUNT(*) AS count FROM visible_tasks WHERE "+bucket.condition+" GROUP BY "+bucket.expr+" ORDER BY "+bucket.expr)
	}
	statement := "WITH visible_tasks AS MATERIALIZED (?) " + strings.Join(branches, " UNION ALL ")
	var rows []struct {
		ResultType string
		Payload    string
	}
	if err := base.Session(&gorm.Session{NewDB: true}).Raw(statement, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := map[string][]map[string]any{"summary": {}, "groups": {}, "trend": {}, "age_buckets": {}, "overdue_buckets": {}}
	for _, row := range rows {
		var cell map[string]any
		if err := json.Unmarshal([]byte(row.Payload), &cell); err != nil {
			return nil, err
		}
		result[row.ResultType] = append(result[row.ResultType], cell)
	}
	if len(result["summary"]) != 1 {
		return nil, fmt.Errorf("invalid workload summary response")
	}
	if len(result["groups"]) > 1000 || len(result["trend"]) > 1000 {
		return nil, ErrAgentResponseTooLarge
	}
	return result, nil
}
