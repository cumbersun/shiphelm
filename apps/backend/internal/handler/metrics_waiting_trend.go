package handler

type waitingTrendDTO struct {
	Period         string  `json:"period"`
	Bucket         string  `json:"bucket"`
	NodeCode       string  `json:"nodeCode" gorm:"column:node_code"`
	Count          int64   `json:"count"`
	AvgWaitingDays float64 `json:"avgWaitingDays" gorm:"column:avg_waiting_days"`
}

func waitingTrendQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	return nodeDwellSamplesCTE(where, excludeOutliers, rules...) + `
    select grain.period,
        to_char(date_trunc(grain.period, r.completed_at at time zone 'Asia/Shanghai'), 'YYYY-MM-DD') as bucket,
        sample.node_code, count(*) as count, avg(sample.waiting_seconds) / 86400 as avg_waiting_days
    from requirement_stage_samples sample
    join valid_delivery_requirements r on r.id = sample.requirement_id
    cross join (values ('month'), ('week')) as grain(period)
    where sample.node_code in ('development', 'testing')` + nodeDwellSampleBoundsJoinWhere("sample", excludeOutliers, rules...) + `
    group by grain.period, bucket, sample.node_code
    order by grain.period, bucket, sample.node_code`
}
