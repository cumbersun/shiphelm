package logic

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Keep the permission-filtered projection and history in the database. Explicit
// materialization prevents the JSON history scan from being repeated for each
// candidate requirement when PostgreSQL underestimates the event cardinality.
// Both aggregates read one snapshot and share the same filtered base.
func agentHistoricalStatistics(query *gorm.DB, n *normalizedAgentRequirementListRequest, columns []string, selectArgs []any) ([]agentStatusPriorityCount, []map[string]any, error) {
	candidateColumns := []string{"r.id", "r.status", "r.priority"}
	baseColumns := []string{"candidate.id", "candidate.status", "candidate.priority"}
	groupColumns := []string{}
	for _, column := range columns {
		// All aliases are generated locally (g0/label0 etc.), never caller SQL.
		pos := strings.LastIndex(column, " AS ")
		expression, alias := column[:pos], column[pos+4:]
		groupColumns = append(groupColumns, alias)
		if expression == "stats_entry.stage" {
			baseColumns = append(baseColumns, "events.stage AS "+alias)
		} else {
			// Generic field groups are JSON arrays. Retain their textual form for
			// the existing dictionary resolver, as with the normal GORM path.
			candidateColumns = append(candidateColumns, "("+expression+")::text AS "+alias)
			baseColumns = append(baseColumns, "candidate."+alias)
		}
	}
	candidates := query.Session(&gorm.Session{}).Select(strings.Join(candidateColumns, ", "), selectArgs...)
	events := agentStatisticsEnteredStageSQL()
	groupSQL := "SELECT '[]'::jsonb"
	if len(groupColumns) > 0 {
		dimensions := strings.Join(groupColumns, ", ")
		groupSQL = `SELECT COALESCE(jsonb_agg(groups), '[]'::jsonb) FROM (
 SELECT ` + dimensions + `, COUNT(DISTINCT id) AS count FROM stats_base
 GROUP BY ` + dimensions + ` LIMIT 1001) groups`
	}
	statement := `WITH stats_candidates AS MATERIALIZED (?),
 stats_events AS MATERIALIZED (` + events + `),
 stats_base AS MATERIALIZED (
 SELECT ` + strings.Join(baseColumns, ", ") + ` FROM stats_candidates candidate
 JOIN stats_events events ON events.requirement_id = candidate.id::text)
 SELECT (SELECT COALESCE(jsonb_agg(totals), '[]'::jsonb) FROM (
 SELECT status, priority, COUNT(DISTINCT id) AS count FROM stats_base GROUP BY status, priority) totals)::text AS totals,
 (` + groupSQL + `)::text AS groups`
	var payload struct{ Totals, Groups string }
	if err := query.Session(&gorm.Session{NewDB: true}).Raw(statement, candidates,
		n.EnteredFrom.UTC(), n.EnteredTo.Add(24*time.Hour).UTC(), n.EnteredStages.Statuses).Scan(&payload).Error; err != nil {
		return nil, nil, err
	}
	var totals []agentStatusPriorityCount
	var groups []map[string]any
	if err := json.Unmarshal([]byte(payload.Totals), &totals); err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal([]byte(payload.Groups), &groups); err != nil {
		return nil, nil, err
	}
	return totals, groups, nil
}
