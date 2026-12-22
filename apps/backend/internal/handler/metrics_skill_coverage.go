package handler

import (
	"fmt"
	"gorm.io/gorm"
	"time"
)

type skillCoverageCounts struct {
	TotalTasks     int64 `json:"totalTasks"`
	CoveredTasks   int64 `json:"coveredTasks"`
	Runs           int64 `json:"runs"`
	SuccessfulRuns int64 `json:"successfulRuns"`
	InProgressRuns int64 `json:"inProgressRuns"`
}
type skillCoveragePeriod struct {
	skillCoverageCounts
	Month string `json:"month"`
}
type skillCoverageRole struct {
	skillCoverageCounts
	NodeCode string `json:"nodeCode"`
}
type skillCoverageDTO struct {
	Roles    []skillCoverageRole   `json:"roles"`
	Summary  skillCoverageCounts   `json:"summary"`
	Trend    []skillCoveragePeriod `json:"trend"`
	Current  skillCoveragePeriod   `json:"current"`
	Previous skillCoveragePeriod   `json:"previous"`
}
type skillCoverageAggregateRow struct {
	Scope                                                          string
	Month                                                          string
	TotalTasks, CoveredTasks, Runs, SuccessfulRuns, InProgressRuns int64
}

// Aggregate matching runs and artifact flags once, rather than rescanning both
// tables for every work item. Artifact flags keep multiple outputs from inflating runs.
func skillCoverageTaskCTEs(where string) string {
	stage := metricsNodeStageCase("n")
	return `with coverage_requirements as materialized (
 select r.id, r.completed_at from requirements r where ` + completedRequirementsWhere(where) + `
 ), eligible as materialized (
 select wi.id, r.id as requirement_id, n.id as node_id, r.completed_at, (` + stage + `) as node_code
 from coverage_requirements r join requirement_nodes n on n.requirement_id=r.id
 join work_items wi on wi.requirement_id::text=r.id::text and n.id::text=wi.requirement_node_id::text
 where wi.deleted_at is null and n.deleted_at is null
 and (` + stage + `) in ('solution_design','ui_design','development','testing')
 ), eligible_runs as materialized (
 select t.id, t.work_item_id, t.requirement_id, t.requirement_node_id, t.status
 from requirement_tasks t
 where exists(select 1 from eligible e where e.id::text=t.work_item_id::text)
 and t.deleted_at is null and t.task_type='EXECUTE_SKILL'
 and (t.started_at is not null or t.status in ('running','success','failed'))
 ), artifact_flags as materialized (
 select a.task_id::text as task_id, bool_or(a.artifact_type='FINAL') as has_final
 from task_artifacts a join eligible_runs t on a.task_id::text=t.id::text
 where a.deleted_at is null and a.status='ACTIVE' and a.artifact_type in ('DRAFT','FINAL')
 group by a.task_id::text
 ), task_counts as materialized (
 select e.*, count(t.id) as runs,
 count(t.id) filter(where t.status in ('running','pending')) as in_progress_runs,
 count(t.id) filter(where t.status='success' and a.has_final) as successful_runs,
 bool_or(a.task_id is not null) as covered
 from eligible e left join eligible_runs t on t.work_item_id::text=e.id::text
 and t.requirement_id::text=e.requirement_id::text
 and (t.requirement_node_id is null or t.requirement_node_id::text=e.node_id::text)
 left join artifact_flags a on a.task_id=t.id::text
 group by e.id, e.requirement_id, e.node_id, e.completed_at, e.node_code
 )`
}

func skillCoverageQuery(where string, start int) string {
	from, to, current, next, previous := pgPlaceholder(start), pgPlaceholder(start+1), pgPlaceholder(start+2), pgPlaceholder(start+3), pgPlaceholder(start+4)
	// Summary/roles/trend use the selected range, while month comparison uses
	// the full previous/current natural months. Restrict the requirement cohort
	// to their union before expensive node, work-item, task and artifact joins.
	scope := fmt.Sprintf(` and (((%s::timestamptz is null or r.completed_at >= %s::timestamptz)
 and (%s::timestamptz is null or r.completed_at < %s::timestamptz))
 or (r.completed_at >= %s::timestamptz and r.completed_at < %s::timestamptz))`, from, from, to, to, previous, next)
	return skillCoverageTaskCTEs(where+scope) + ` select p.scope,p.month,count(*) as total_tasks,count(*) filter(where covered) as covered_tasks,
 coalesce(sum(runs),0) as runs,coalesce(sum(successful_runs),0) as successful_runs, coalesce(sum(in_progress_runs),0) as in_progress_runs
 from task_counts cross join lateral (values
 ('summary','',(` + from + `::timestamptz is null or completed_at>=` + from + `::timestamptz) and (` + to + `::timestamptz is null or completed_at<` + to + `::timestamptz)),
 ('role',node_code,(` + from + `::timestamptz is null or completed_at>=` + from + `::timestamptz) and (` + to + `::timestamptz is null or completed_at<` + to + `::timestamptz)),
 ('trend',to_char(completed_at at time zone 'Asia/Shanghai','YYYY-MM'),(` + from + `::timestamptz is null or completed_at>=` + from + `::timestamptz) and (` + to + `::timestamptz is null or completed_at<` + to + `::timestamptz)),
 ('current','',completed_at>=` + current + `::timestamptz and completed_at<` + next + `::timestamptz),
 ('previous','',completed_at>=` + previous + `::timestamptz and completed_at<` + current + `::timestamptz)
 ) p(scope,month,included) where p.included group by p.scope,p.month order by p.scope,p.month`
}

func loadSkillCoverage(db *gorm.DB, f metricsFilter) (*skillCoverageDTO, error) {
	zone := time.FixedZone("Asia/Shanghai", 8*3600)
	anchor := time.Now().In(zone)
	if f.To != nil {
		anchor = f.To.Add(-time.Nanosecond).In(zone)
	}
	current := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, zone)
	previous := current.AddDate(0, -1, 0)
	where, args := f.baseWhere(1)
	query := skillCoverageQuery(where, len(args)+1)
	args = append(args, f.From, f.To, current, current.AddDate(0, 1, 0), previous)
	var rows []skillCoverageAggregateRow
	if err := db.Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("skill coverage: %w", err)
	}
	out := &skillCoverageDTO{Roles: []skillCoverageRole{}, Trend: []skillCoveragePeriod{}, Current: skillCoveragePeriod{Month: current.Format("2006-01")}, Previous: skillCoveragePeriod{Month: previous.Format("2006-01")}}
	for _, row := range rows {
		counts := skillCoverageCounts{row.TotalTasks, row.CoveredTasks, row.Runs, row.SuccessfulRuns, row.InProgressRuns}
		switch row.Scope {
		case "role":
			out.Roles = append(out.Roles, skillCoverageRole{counts, row.Month})
		case "summary":
			out.Summary = counts
		case "current":
			out.Current.skillCoverageCounts = counts
		case "previous":
			out.Previous.skillCoverageCounts = counts
		case "trend":
			out.Trend = append(out.Trend, skillCoveragePeriod{counts, row.Month})
		}
	}
	return out, nil
}
