package handler

// Both grains share the overview cohort; weeks begin Monday in Shanghai time.
type deliveryCycleTrendDTO struct {
	Period  string  `json:"period"`
	Bucket  string  `json:"bucket"`
	Count   int64   `json:"count"`
	AvgDays float64 `json:"avgDays" gorm:"column:avg_days"`
	P10Days float64 `json:"p10Days" gorm:"column:p10_days"`
	P20Days float64 `json:"p20Days" gorm:"column:p20_days"`
	P30Days float64 `json:"p30Days" gorm:"column:p30_days"`
	P40Days float64 `json:"p40Days" gorm:"column:p40_days"`
	P50Days float64 `json:"p50Days" gorm:"column:p50_days"`
	P60Days float64 `json:"p60Days" gorm:"column:p60_days"`
	P70Days float64 `json:"p70Days" gorm:"column:p70_days"`
	P80Days float64 `json:"p80Days" gorm:"column:p80_days"`
	P90Days float64 `json:"p90Days" gorm:"column:p90_days"`
}

func deliveryCycleTrendQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	return `with scoped_requirements as (
        select r.* from requirements r where ` + completedRequirementsWhere(where) + `
    ), node_span as (
        select n.requirement_id, ` + deliveryCycleNodeStarts + `
        from requirement_nodes n join scoped_requirements sr on sr.id = n.requirement_id
        where n.deleted_at is null group by n.requirement_id
    )` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, base as (
        select r.completed_at, ` + deliveryCycleSecondsExpr + ` as cycle_seconds
        from scoped_requirements r left join node_span on node_span.requirement_id = r.id
        where true ` + deliveryCycleOutlierWhere(excludeOutliers, rules...) + `
    )
    select grain.period,
        to_char(date_trunc(grain.period, completed_at at time zone 'Asia/Shanghai'), 'YYYY-MM-DD') as bucket,
        count(*) as count,
        avg(cycle_seconds) / 86400 as avg_days,
        percentile_cont(0.1) within group (order by cycle_seconds) / 86400 as p10_days,
        percentile_cont(0.2) within group (order by cycle_seconds) / 86400 as p20_days,
        percentile_cont(0.3) within group (order by cycle_seconds) / 86400 as p30_days,
        percentile_cont(0.4) within group (order by cycle_seconds) / 86400 as p40_days,
        percentile_cont(0.5) within group (order by cycle_seconds) / 86400 as p50_days,
        percentile_cont(0.6) within group (order by cycle_seconds) / 86400 as p60_days,
        percentile_cont(0.7) within group (order by cycle_seconds) / 86400 as p70_days,
        percentile_cont(0.8) within group (order by cycle_seconds) / 86400 as p80_days,
        percentile_cont(0.9) within group (order by cycle_seconds) / 86400 as p90_days
    from base cross join (values ('month'), ('week')) as grain(period)
    group by grain.period, bucket order by grain.period, bucket`
}
