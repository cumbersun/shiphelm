package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

// metrics_handler.go 提供「数据与度量」首批指标的只读聚合接口：
//
//	GET /api/metrics/overview
//
// 一次返回 8 个指标：
//  1. 需求交付周期    deliveryCycle           requirements.completed_at - 指定节点.started_at（status=DONE）
//  2. 节点停留时长    nodeDwell[]             在统一端到端交付区间内按七阶段完成边界切分，并拆分实际执行与等待（同一有效需求母集）
//     旧口径对照      nodeDwellLegacy[]       当前节点 completed_at - started_at（其余样本筛选与新口径一致）
//  3. Agent 任务成功率 agentTaskSuccess        requirement_tasks 成功数 / 总数（task_type=EXECUTE_SKILL，平台所有任务皆为技能执行）
//  4. Agent 有效覆盖率 agentCoverage           有技能任务产出的 FINAL 产物的需求 / 需求总数
//  5. Agent 产物采纳率 agentArtifactAdoption   技能任务产出的 FINAL 产物 / 该任务全部 active 产物（DRAFT/FINAL 近似采纳）
//  6. 审查节点耗时       qualityReview.reviewDuration        质量审查工作项 completed_at - started_at
//  7. AI 建议采纳率     qualityReview.suggestionAdoption     时间范围内全部质量审查轮次的 applied 建议 / 有效建议
//  8. 检查项占比         qualityReview.checkItemDistribution 时间范围内全部质量审查轮次各审查视角有效检查项 / 有效检查项总数
//
// 过滤维度（query 参数，均可选）：projectId、businessId、spaceId、from、to、requirementStatus、excludeDeliveryOutliers。
// from/to 在“已完成需求”范围作用于 requirements.completed_at，在“全部需求”范围作用于 requirements.created_at；
// PRD 质量审查指标独立按 work_items.completed_at / Mongo 审查轮次 createdAt 过滤，不受需求状态开关影响。
// requirementStatus 默认 completed，可选 all；交付周期仍只统计有完成时间的 DONE 需求。
// excludeDeliveryOutliers 默认 true，会排除周期小于 0.1 天、大于 31 天，或任一核心阶段等待超过 31 天的交付样本。
// 始终排除测试空间及其业务线；显式选择该空间也不会纳入度量。
//
// 口径说明：
//   - 平台 requirement_tasks.task_type 目前恒为 "EXECUTE_SKILL"，即全部是技能/Agent 执行任务；
//     人工工作走节点/工作项，不落 requirement_tasks。故「Agent 任务」== 全部 requirement_tasks。
//   - 「产物被采纳」用 task_artifacts.artifact_type='FINAL'（active）近似，平台暂无独立采纳决策记录。

const agentTaskType = "EXECUTE_SKILL"
const metricsExcludedTestSpaceID = "96db050c-e893-4e76-89d2-41554ed2da69"
const metricsUnassignedBusinessID = "__UNASSIGNED__"

// developmentRoleKeys defines roles that count as R&D participants in delivery metrics.
// Product, design, QA, ops and support roles such as PM/PD/UI/QC/OPS/TS are intentionally excluded.
var developmentRoleKeys = []string{"DEV", "RD", "BE", "FE", "WBE", "APP", "ANDROID", "ENGINE", "API", "BI", "DBA", "WS", "ADMIN"}

// nodeDwellStages 用卡片系列和特殊卡片编码映射七个核心业务节点。
// 阶段聚合仅针对产品需求，并使用固定的端到端有效需求母集，确保各阶段逐需求区间可加总还原产品交付周期。
var nodeDwellStages = []struct {
	Code    string
	Label   string
	Prefix  string
	Aliases []string
}{
	{"solution_design", "需求方案设计", "P", []string{"research_1"}},
	{"ui_design", "UI设计", "D", []string{"design_1"}},
	{"development", "需求开发", "V", []string{"design_2"}},
	{"testing", "需求测试", "T", []string{"design_3"}},
	{"acceptance", "需求验收", "", []string{"P7", "D3", "implement_1"}},
	{"release", "需求发布", "O", []string{"acceptance_1"}},
	{"online_acceptance", "线上验收", "", []string{"release_1"}},
}

// ───────────────────────── 过滤器 ─────────────────────────

type metricsFilter struct {
	ProjectID               string
	BusinessID              string
	SpaceID                 string
	RequirementStatus       string
	ExcludeDeliveryOutliers bool
	OutlierRules            deliveryOutlierRules
	From                    *time.Time
	To                      *time.Time
}

func parseMetricsFilter(r *http.Request) metricsFilter {
	q := r.URL.Query()
	f := metricsFilter{
		OutlierRules:            parseDeliveryOutlierRules(q),
		ProjectID:               strings.TrimSpace(q.Get("projectId")),
		BusinessID:              strings.TrimSpace(q.Get("businessId")),
		SpaceID:                 strings.TrimSpace(q.Get("spaceId")),
		RequirementStatus:       normalizeRequirementStatusScope(q.Get("requirementStatus")),
		ExcludeDeliveryOutliers: parseMetricsBoolDefault(q.Get("excludeDeliveryOutliers"), true),
	}
	if from, ok := parseMetricsTime(q.Get("from"), false); ok {
		f.From = &from
	}
	if to, ok := parseMetricsTime(q.Get("to"), true); ok {
		f.To = &to
	}
	return f
}

// parseMetricsTime 接受 RFC3339 或 YYYY-MM-DD 两种格式。
// 纯日期使用 Asia/Shanghai；from 取当日 00:00（含），to 取次日 00:00（即「<」上界，等价于含当日全天）。
func parseMetricsTime(raw string, isUpperBound bool) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation("2006-01-02", raw, time.FixedZone("Asia/Shanghai", 8*3600)); err == nil {
		if isUpperBound {
			t = t.AddDate(0, 0, 1)
		}
		return t, true
	}
	return time.Time{}, false
}

func parseMetricsBoolDefault(raw string, defaultValue bool) bool {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return defaultValue
	}
	switch raw {
	case "false", "0", "no", "off":
		return false
	case "true", "1", "yes", "on":
		return true
	default:
		return defaultValue
	}
}

// where 构建作用于 requirements 别名 r 的 WHERE 片段（不含 "where" 关键字），时间范围默认按完成时间过滤。
// 业务线过滤用 EXISTS 子查询而非 JOIN，避免一对多关联导致聚合行翻倍。
func (f metricsFilter) where(startIndex int) (string, []any) {
	return f.whereWithTimeColumn(startIndex, "r.completed_at")
}

// weeklyTrendWhere expands the selected date range to complete Shanghai
// calendar weeks. A trend bucket labelled with its Monday must represent the
// entire Monday-through-Sunday interval, even when the page filter starts or
// ends in the middle of that week.
func (f metricsFilter) weeklyTrendWhere(startIndex int) (string, []any) {
	const daysPerWeek = 7
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	weekStart := func(value time.Time) time.Time {
		local := value.In(location)
		dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
		weekdayOffset := (int(dayStart.Weekday()) + daysPerWeek - int(time.Monday)) % daysPerWeek
		return dayStart.AddDate(0, 0, -weekdayOffset)
	}
	expanded := f
	if f.From != nil {
		from := weekStart(*f.From)
		expanded.From = &from
	}
	if f.To != nil {
		// To is already an exclusive bound. Move it to the first Monday that
		// does not precede it so the final displayed week is also complete.
		to := f.To.In(location)
		weekEnd := weekStart(*f.To)
		if !to.Equal(weekEnd) {
			weekEnd = weekEnd.AddDate(0, 0, daysPerWeek)
		}
		expanded.To = &weekEnd
	}
	return expanded.where(startIndex)
}

// scopedWhere 构建受“已完成/全部”切换影响的指标范围：
// 已完成按 completed_at 圈时间；全部按 created_at 圈时间，避免未完成需求因 completed_at 为空被过滤掉。
func (f metricsFilter) scopedWhere(startIndex int) (string, []any) {
	timeColumn := "r.completed_at"
	if normalizeRequirementStatusScope(f.RequirementStatus) == "all" {
		timeColumn = "r.created_at"
	}
	where, args := f.whereWithTimeColumn(startIndex, timeColumn)
	return scopedRequirementsWhere(where, f.RequirementStatus), args
}

// baseWhere 只应用空间/项目/业务线，不应用时间与状态，用于展示当前范围的全局需求总量。
func (f metricsFilter) baseWhere(startIndex int) (string, []any) {
	return f.whereWithTimeColumn(startIndex, "")
}

// exclusionWhere 用于解释“不纳入交付周期计算”的候选样本。
// 已完成范围按 completed_at 圈选；全部范围与主指标一致，全部按 created_at 圈选。
func (f metricsFilter) exclusionWhere(startIndex int) (string, []any) {
	if normalizeRequirementStatusScope(f.RequirementStatus) != "all" {
		where, args := f.whereWithTimeColumn(startIndex, "r.completed_at")
		return completedRequirementsWhere(where), args
	}
	return f.whereWithTimeColumn(startIndex, "r.created_at")
}

// Exclude both directly linked business lines and children of an excluded parent.
func metricsBusinessAllowedSQL(businessIDExpression string) string {
	return `not exists (
		select 1 from business metrics_business
		join space_business metrics_space_business on
			(metrics_space_business.business_id = metrics_business.id or metrics_space_business.business_id = metrics_business.parent_id)
			and metrics_space_business.deleted_at is null
		where metrics_business.id::text = ` + businessIDExpression + `
			and metrics_space_business.space_id = '` + metricsExcludedTestSpaceID + `'
	)`
}

func (f metricsFilter) whereWithTimeColumn(startIndex int, timeColumn string) (string, []any) {
	conds := []string{"r.deleted_at is null"}
	var args []any
	next := func() string {
		return fmt.Sprintf("$%d", startIndex+len(args))
	}
	if f.ProjectID != "" {
		conds = append(conds, "r.project_id = "+next())
		args = append(args, f.ProjectID)
	}
	if f.SpaceID != "" {
		conds = append(conds, "r.project_id in (select id from projects where deleted_at is null and space_id = "+next()+")")
		args = append(args, f.SpaceID)
	}
	conds = append(conds, "not exists (select 1 from projects metrics_project where metrics_project.id = r.project_id and metrics_project.space_id = "+next()+")")
	args = append(args, metricsExcludedTestSpaceID)
	conds = append(conds, metricsBusinessAllowedSQL("coalesce(r.lead_business_id, (select metrics_owner.lead_business_id from projects metrics_owner where metrics_owner.id = r.project_id))::text"))
	if f.BusinessID != "" {
		ownershipExists := `exists (
			select 1
			from business ownership_business
			left join projects owner_project on owner_project.id = r.project_id
			where ownership_business.deleted_at is null
				and ownership_business.id = coalesce(r.lead_business_id, owner_project.lead_business_id)`
		if f.BusinessID == metricsUnassignedBusinessID {
			conds = append(conds, "not "+ownershipExists+")")
		} else {
			businessScope := next()
			args = append(args, f.BusinessID)
			businessScopeSQL := `(select bscope.id from business bscope where bscope.deleted_at is null and (bscope.id = ` + businessScope + ` or bscope.parent_id = ` + businessScope + `))`
			conds = append(conds, ownershipExists+" and ownership_business.id in "+businessScopeSQL+")")
		}
	}
	if f.From != nil {
		if timeColumn != "" {
			conds = append(conds, timeColumn+" >= "+next())
			args = append(args, *f.From)
		}
	}
	if f.To != nil {
		if timeColumn != "" {
			conds = append(conds, timeColumn+" < "+next())
			args = append(args, *f.To)
		}
	}
	return strings.Join(conds, " and "), args
}

func (f metricsFilter) echo() metricsFilterDTO {
	rules := effectiveDeliveryOutlierRules(f.OutlierRules)
	dto := metricsFilterDTO{DeliveryCycleMinDays: rules.MinDays, DeliveryCycleMaxDays: rules.MaxDays, DeliveryStageWaitMaxDays: rules.StageWaitDays, ProjectID: f.ProjectID, BusinessID: f.BusinessID, SpaceID: f.SpaceID, RequirementStatus: f.RequirementStatus, ExcludeDeliveryOutliers: f.ExcludeDeliveryOutliers}
	if f.From != nil {
		dto.From = f.From.Format(time.RFC3339)
	}
	if f.To != nil {
		dto.To = f.To.Format(time.RFC3339)
	}
	return dto
}

// ───────────────────────── 响应 DTO ─────────────────────────

type metricsFilterDTO struct {
	DeliveryCycleMinDays     float64 `json:"deliveryCycleMinDays"`
	DeliveryCycleMaxDays     float64 `json:"deliveryCycleMaxDays"`
	DeliveryStageWaitMaxDays float64 `json:"deliveryStageWaitMaxDays"`
	ProjectID                string  `json:"projectId,omitempty"`
	BusinessID               string  `json:"businessId,omitempty"`
	SpaceID                  string  `json:"spaceId,omitempty"`
	RequirementStatus        string  `json:"requirementStatus,omitempty"`
	ExcludeDeliveryOutliers  bool    `json:"excludeDeliveryOutliers"`
	From                     string  `json:"from,omitempty"`
	To                       string  `json:"to,omitempty"`
}

type deliveryCycleDTO struct {
	Count      int64   `json:"count"`
	AvgSeconds float64 `json:"avgSeconds"`
	AvgDays    float64 `json:"avgDays"`
	P10Days    float64 `json:"p10Days"`
	P20Days    float64 `json:"p20Days"`
	P30Days    float64 `json:"p30Days"`
	P40Days    float64 `json:"p40Days"`
	P50Seconds float64 `json:"p50Seconds"`
	P50Days    float64 `json:"p50Days"`
	P60Days    float64 `json:"p60Days"`
	P70Days    float64 `json:"p70Days"`
	P80Seconds float64 `json:"p80Seconds"`
	P90Seconds float64 `json:"p90Seconds"`
	P80Days    float64 `json:"p80Days"`
	P90Days    float64 `json:"p90Days"`
}

type deliveryCycleSegmentDTO struct {
	Segment    string  `json:"segment"`
	Label      string  `json:"label"`
	Count      int64   `json:"count"`
	AvgSeconds float64 `json:"avgSeconds"`
	AvgDays    float64 `json:"avgDays"`
	P50Seconds float64 `json:"p50Seconds"`
	P50Days    float64 `json:"p50Days"`
	P80Seconds float64 `json:"p80Seconds"`
	P90Seconds float64 `json:"p90Seconds"`
	P80Days    float64 `json:"p80Days"`
	P90Days    float64 `json:"p90Days"`
}

type nodeDwellDTO struct {
	NodeCode            string  `json:"nodeCode"`
	Title               string  `json:"title"`
	ScopeCount          int64   `json:"scopeCount"`
	Count               int64   `json:"count"`
	ExcludedCount       int64   `json:"excludedCount"`
	AvgSeconds          float64 `json:"avgSeconds"`
	AvgHours            float64 `json:"avgHours"`
	AvgExecutionSeconds float64 `json:"avgExecutionSeconds"`
	AvgExecutionHours   float64 `json:"avgExecutionHours"`
	AvgWaitingSeconds   float64 `json:"avgWaitingSeconds"`
	AvgWaitingHours     float64 `json:"avgWaitingHours"`
	P50Seconds          float64 `json:"p50Seconds"`
	P50Hours            float64 `json:"p50Hours"`
	P90Seconds          float64 `json:"p90Seconds"`
	P90Hours            float64 `json:"p90Hours"`
}

type nodeDwellAggregateRow struct {
	NodeCode      string  `gorm:"column:node_code"`
	ScopeCount    int64   `gorm:"column:scope_count"`
	Count         int64   `gorm:"column:cnt"`
	ExcludedCount int64   `gorm:"column:excluded_count"`
	Avg           float64 `gorm:"column:avg_seconds"`
	AvgExecution  float64 `gorm:"column:avg_execution_seconds"`
	AvgWaiting    float64 `gorm:"column:avg_waiting_seconds"`
	P50           float64 `gorm:"column:p50_seconds"`
	P90           float64 `gorm:"column:p90_seconds"`
}

type agentTaskSuccessDTO struct {
	Total               int64   `json:"total"`
	Success             int64   `json:"success"`
	Failed              int64   `json:"failed"`
	Cancelled           int64   `json:"cancelled"`
	Running             int64   `json:"running"`
	Pending             int64   `json:"pending"`
	Other               int64   `json:"other"`
	Finished            int64   `json:"finished"`            // success + failed + cancelled
	SuccessRate         float64 `json:"successRate"`         // success / total（发起总数口径）
	SuccessRateFinished float64 `json:"successRateFinished"` // success / finished（已结束口径）
}

type agentCoverageDTO struct {
	TotalRequirements   int64   `json:"totalRequirements"`
	CoveredRequirements int64   `json:"coveredRequirements"`
	CoverageRate        float64 `json:"coverageRate"`
}

type agentArtifactAdoptionDTO struct {
	Total        int64   `json:"total"`
	Adopted      int64   `json:"adopted"`
	AdoptionRate float64 `json:"adoptionRate"`
}

type requirementSummaryDTO struct {
	Total     int64 `json:"total"`
	Completed int64 `json:"completed"`
}

type metricsOverviewResp struct {
	SkillCoverage              *skillCoverageDTO         `json:"skillCoverage"`
	WaitingTrend               []waitingTrendDTO         `json:"waitingTrend"`
	DeliveryFormSegments       []deliveryCycleSegmentDTO `json:"deliveryCycleFormSegments"`
	DeliveryCycleTrend         []deliveryCycleTrendDTO   `json:"deliveryCycleTrend"`
	Filter                     metricsFilterDTO          `json:"filter"`
	RequirementSummary         requirementSummaryDTO     `json:"requirementSummary"`
	DeliveryCycle              deliveryCycleDTO          `json:"deliveryCycle"`
	DeliveryCycleSegments      []deliveryCycleSegmentDTO `json:"deliveryCycleSegments"`
	DeliveryRoleSegments       []deliveryCycleSegmentDTO `json:"deliveryCycleRoleSegments"`
	DeliveryPrioritySegments   []deliveryCycleSegmentDTO `json:"deliveryCyclePrioritySegments"`
	DeliveryComplexitySegments []deliveryCycleSegmentDTO `json:"deliveryCycleComplexitySegments"`
	NodeDwell                  []nodeDwellDTO            `json:"nodeDwell"`
	NodeDwellLegacy            []nodeDwellDTO            `json:"nodeDwellLegacy"`
	AgentTaskSuccess           agentTaskSuccessDTO       `json:"agentTaskSuccess"`
	AgentCoverage              agentCoverageDTO          `json:"agentCoverage"`
	AgentArtifactAdoption      agentArtifactAdoptionDTO  `json:"agentArtifactAdoption"`
	QualityReview              qualityReviewMetricsDTO   `json:"qualityReview"`
}

type deliveryCycleDetailItemDTO struct {
	DeliveryStartedAt       string   `json:"delivery_started_at,omitempty"`
	RequirementID           string   `json:"requirement_id"`
	StoryID                 string   `json:"story_id"`
	StoryKey                string   `json:"story_key"`
	StoryName               string   `json:"story_name"`
	StoryURL                string   `json:"story_url,omitempty"`
	ProjectName             string   `json:"project_name"`
	BusinessName            string   `json:"business_name"`
	Iteration               string   `json:"iteration"`
	AllWorkDays             float64  `json:"all_work_days"`
	DevelopmentRoleCount    int      `json:"development_role_count,omitempty"`
	DevelopmentRoles        string   `json:"development_roles,omitempty"`
	Segment                 string   `json:"segment"`
	DeliveryDays            *float64 `json:"delivery_days,omitempty"`
	CreateAt                string   `json:"create_at"`
	FinishTime              string   `json:"finish_time"`
	ReasonCode              string   `json:"reason_code,omitempty"`
	Reason                  string   `json:"reason,omitempty"`
	Status                  string   `json:"status,omitempty"`
	NodeCode                string   `json:"node_code,omitempty"`
	NodeTitle               string   `json:"node_title,omitempty"`
	DwellDays               *float64 `json:"dwell_days,omitempty"`
	ExecutionDays           *float64 `json:"execution_days,omitempty"`
	WaitingDays             *float64 `json:"waiting_days,omitempty"`
	PreviousNodeCompletedAt string   `json:"previous_node_completed_at,omitempty"`
	NodeStartedAt           string   `json:"node_started_at,omitempty"`
	NodeCompletedAt         string   `json:"node_completed_at,omitempty"`
}

type deliveryCycleDetailsResp struct {
	Configured bool                         `json:"configured"`
	Source     string                       `json:"source"`
	Segment    string                       `json:"segment"`
	Total      int                          `json:"total"`
	Limit      int                          `json:"limit"`
	Offset     int                          `json:"offset"`
	HasMore    bool                         `json:"hasMore"`
	Items      []deliveryCycleDetailItemDTO `json:"items"`
}

type metricsPage struct {
	Limit  int
	Offset int
}

func parseMetricsPage(r *http.Request) metricsPage {
	const defaultLimit = 200
	const maxLimit = 500
	page := metricsPage{Limit: defaultLimit}
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			page.Limit = value
		}
	}
	if page.Limit > maxLimit {
		page.Limit = maxLimit
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value >= 0 {
			page.Offset = value
		}
	}
	return page
}

type businessDeliveryRowDTO struct {
	BusinessID       string                   `json:"businessId"`
	BusinessName     string                   `json:"businessName"`
	Level            string                   `json:"level"`
	ParentBusinessID string                   `json:"parentBusinessId,omitempty"`
	Total            int64                    `json:"total"`
	Completed        int64                    `json:"completed"`
	SampleCount      int64                    `json:"sampleCount"`
	ExcludedCount    int64                    `json:"excludedCount"`
	AvgDeliveryDays  *float64                 `json:"avgDeliveryDays,omitempty"`
	AvgDeliveryHours *float64                 `json:"avgDeliveryHours,omitempty"`
	Children         []businessDeliveryRowDTO `json:"children,omitempty"`
}

type businessDeliveryResp struct {
	Filter metricsFilterDTO         `json:"filter"`
	Items  []businessDeliveryRowDTO `json:"items"`
}

// ───────────────────────── Handler ─────────────────────────

type metricsOverviewAggregateRow struct {
	Segment string  `gorm:"column:segment"`
	Count   int64   `gorm:"column:cnt"`
	Avg     float64 `gorm:"column:avg_seconds"`
	P50     float64 `gorm:"column:p50_seconds"`
	P80     float64 `gorm:"column:p80_seconds"`
	P90     float64 `gorm:"column:p90_seconds"`
}

type metricsOverviewDeliveryAggregateRow struct {
	Metric  string  `gorm:"column:metric"`
	Segment string  `gorm:"column:segment"`
	Count   int64   `gorm:"column:cnt"`
	Avg     float64 `gorm:"column:avg_seconds"`
	P10     float64 `gorm:"column:p10_seconds"`
	P20     float64 `gorm:"column:p20_seconds"`
	P30     float64 `gorm:"column:p30_seconds"`
	P40     float64 `gorm:"column:p40_seconds"`
	P50     float64 `gorm:"column:p50_seconds"`
	P60     float64 `gorm:"column:p60_seconds"`
	P70     float64 `gorm:"column:p70_seconds"`
	P80     float64 `gorm:"column:p80_seconds"`
	P90     float64 `gorm:"column:p90_seconds"`
}

type metricsOverviewCycleRow struct {
	Count int64   `gorm:"column:cnt"`
	Avg   float64 `gorm:"column:avg_seconds"`
	P10   float64 `gorm:"column:p10_seconds"`
	P20   float64 `gorm:"column:p20_seconds"`
	P30   float64 `gorm:"column:p30_seconds"`
	P40   float64 `gorm:"column:p40_seconds"`
	P50   float64 `gorm:"column:p50_seconds"`
	P60   float64 `gorm:"column:p60_seconds"`
	P70   float64 `gorm:"column:p70_seconds"`
	P80   float64 `gorm:"column:p80_seconds"`
	P90   float64 `gorm:"column:p90_seconds"`
}

type metricsOverviewSQLData struct {
	requirementSummary struct {
		Total     int64 `gorm:"column:total"`
		Completed int64 `gorm:"column:completed"`
	}
	deliveryCycle        metricsOverviewCycleRow
	deliverySegments     []metricsOverviewAggregateRow
	deliveryRoleSegments []metricsOverviewAggregateRow
	deliveryPriority     []metricsOverviewAggregateRow
	deliveryComplexity   []metricsOverviewAggregateRow
	deliveryForms        []metricsOverviewAggregateRow
	deliveryTrend        []deliveryCycleTrendDTO
	waitingTrend         []waitingTrendDTO
	nodeDwell            []nodeDwellAggregateRow
	nodeDwellLegacy      []nodeDwellAggregateRow
	skillCoverage        *skillCoverageDTO
}

// loadMetricsOverviewSQLData runs the expensive, independent SQL aggregates concurrently.
// The historical legacy node scan is intentionally omitted from the default overview;
// the current UI only consumes the latest node dwell metric.
func loadMetricsOverviewSQLData(ctx context.Context, db *gorm.DB, f metricsFilter) (metricsOverviewSQLData, error) {
	where, args := f.where(1)
	weeklyTrendWhere, weeklyTrendArgs := f.weeklyTrendWhere(1)
	globalWhere, globalArgs := f.baseWhere(1)
	out := metricsOverviewSQLData{
		deliverySegments:     []metricsOverviewAggregateRow{},
		deliveryRoleSegments: []metricsOverviewAggregateRow{},
		deliveryPriority:     []metricsOverviewAggregateRow{},
		deliveryComplexity:   []metricsOverviewAggregateRow{},
		deliveryForms:        []metricsOverviewAggregateRow{},
		deliveryTrend:        []deliveryCycleTrendDTO{},
		waitingTrend:         []waitingTrendDTO{},
		nodeDwell:            []nodeDwellAggregateRow{},
		nodeDwellLegacy:      []nodeDwellAggregateRow{},
	}
	eg, queryCtx := errgroup.WithContext(ctx)
	// The overview contains eight independent aggregates. The database pool is
	// configured with ten open connections, so keep one connection available
	// for request middleware while allowing the aggregates to finish in two
	// waves instead of the previous three.
	eg.SetLimit(8)

	eg.Go(func() error {
		q := `select count(distinct r.id) as total,
			count(distinct r.id) filter (where r.status = 'DONE' and r.completed_at is not null) as completed
			from requirements r where ` + globalWhere
		return db.WithContext(queryCtx).Raw(q, globalArgs...).Scan(&out.requirementSummary).Error
	})
	eg.Go(func() error {
		var rows []metricsOverviewDeliveryAggregateRow
		if err := db.WithContext(queryCtx).Raw(deliveryCycleSharedAggregatesQuery(where, f.ExcludeDeliveryOutliers, f.OutlierRules), args...).Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			switch row.Metric {
			case "overall":
				out.deliveryCycle = metricsOverviewCycleRow{Count: row.Count, Avg: row.Avg, P10: row.P10, P20: row.P20, P30: row.P30, P40: row.P40, P50: row.P50, P60: row.P60, P70: row.P70, P80: row.P80, P90: row.P90}
			case "segment":
				out.deliverySegments = append(out.deliverySegments, metricsOverviewAggregateRow{Segment: row.Segment, Count: row.Count, Avg: row.Avg, P50: row.P50, P80: row.P80, P90: row.P90})
			case "priority":
				out.deliveryPriority = append(out.deliveryPriority, metricsOverviewAggregateRow{Segment: row.Segment, Count: row.Count, Avg: row.Avg, P50: row.P50, P80: row.P80, P90: row.P90})
			case "complexity":
				out.deliveryComplexity = append(out.deliveryComplexity, metricsOverviewAggregateRow{Segment: row.Segment, Count: row.Count, Avg: row.Avg, P50: row.P50, P80: row.P80, P90: row.P90})
			case "form":
				out.deliveryForms = append(out.deliveryForms, metricsOverviewAggregateRow{Segment: row.Segment, Count: row.Count, Avg: row.Avg, P50: row.P50, P80: row.P80, P90: row.P90})
			}
		}
		return nil
	})
	eg.Go(func() error {
		return db.WithContext(queryCtx).Raw(deliveryCycleSegmentsQuery(where, f.ExcludeDeliveryOutliers, f.OutlierRules), args...).Scan(&out.deliverySegments).Error
	})
	eg.Go(func() error {
		return db.WithContext(queryCtx).Raw(deliveryCycleRoleSegmentsQuery(where, f.ExcludeDeliveryOutliers, f.OutlierRules), args...).Scan(&out.deliveryRoleSegments).Error
	})
	eg.Go(func() error {
		return db.WithContext(queryCtx).Raw(deliveryCycleTrendQuery(weeklyTrendWhere, f.ExcludeDeliveryOutliers, f.OutlierRules), weeklyTrendArgs...).Scan(&out.deliveryTrend).Error
	})
	eg.Go(func() error {
		return db.WithContext(queryCtx).Raw(waitingTrendQuery(where, f.ExcludeDeliveryOutliers, f.OutlierRules), args...).Scan(&out.waitingTrend).Error
	})
	eg.Go(func() error {
		return db.WithContext(queryCtx).Raw(nodeDwellAggregateQuery(where, f.ExcludeDeliveryOutliers, f.OutlierRules), args...).Scan(&out.nodeDwell).Error
	})
	// nodeDwellLegacy is a historical comparison mode that is currently hidden
	// in the UI. Do not run its second full node scan on every overview request;
	// keep the response field for API compatibility and load it only through a
	// dedicated drilldown if that mode is exposed again.
	eg.Go(func() error {
		var err error
		out.skillCoverage, err = loadSkillCoverage(db.WithContext(queryCtx), f)
		return err
	})
	if err := eg.Wait(); err != nil {
		return metricsOverviewSQLData{}, err
	}
	return out, nil
}

// loadMetricsOverviewSummaryData is intentionally limited to the two cards
// needed to render the page shell. It avoids node dwell, skill coverage,
// waiting-trend and quality-review scans when the full dashboard is still
// loading.
func loadMetricsOverviewSummaryData(ctx context.Context, db *gorm.DB, f metricsFilter) (metricsOverviewResp, error) {
	globalWhere, globalArgs := f.baseWhere(1)
	var requirementSummary struct {
		Total     int64 `gorm:"column:total"`
		Completed int64 `gorm:"column:completed"`
	}
	if err := db.WithContext(ctx).Raw(`select count(distinct r.id) as total,
		count(distinct r.id) filter (where r.status = 'DONE' and r.completed_at is not null) as completed
		from requirements r where `+globalWhere, globalArgs...).Scan(&requirementSummary).Error; err != nil {
		return metricsOverviewResp{}, err
	}

	where, args := f.where(1)
	var row metricsOverviewCycleRow
	if err := db.WithContext(ctx).Raw(deliveryCycleOverviewQuery(where, f.ExcludeDeliveryOutliers, f.OutlierRules), args...).Scan(&row).Error; err != nil {
		return metricsOverviewResp{}, err
	}
	return metricsOverviewResp{
		Filter:             f.echo(),
		RequirementSummary: requirementSummaryDTO{Total: requirementSummary.Total, Completed: requirementSummary.Completed},
		DeliveryCycle: deliveryCycleDTO{
			Count: row.Count, AvgSeconds: round2(row.Avg), AvgDays: round2(row.Avg / 86400),
			P50Seconds: round2(row.P50), P50Days: round2(row.P50 / 86400),
			P80Seconds: round2(row.P80), P80Days: round2(row.P80 / 86400),
			P90Seconds: round2(row.P90), P90Days: round2(row.P90 / 86400),
		},
		DeliveryCycleSegments:      []deliveryCycleSegmentDTO{},
		DeliveryRoleSegments:       []deliveryCycleSegmentDTO{},
		DeliveryPrioritySegments:   []deliveryCycleSegmentDTO{},
		DeliveryComplexitySegments: []deliveryCycleSegmentDTO{},
		DeliveryFormSegments:       []deliveryCycleSegmentDTO{},
		DeliveryCycleTrend:         []deliveryCycleTrendDTO{},
		WaitingTrend:               []waitingTrendDTO{},
		NodeDwell:                  []nodeDwellDTO{},
		NodeDwellLegacy:            []nodeDwellDTO{},
		AgentTaskSuccess:           agentTaskSuccessDTO{},
		AgentCoverage:              agentCoverageDTO{},
		AgentArtifactAdoption:      agentArtifactAdoptionDTO{},
		QualityReview:              qualityReviewMetricsDTO{CheckItemDistribution: []qualityCheckItemDistributionDTO{}},
	}, nil
}

func GetMetricsOverviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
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
		ctx := r.Context()
		db := svcCtx.DefaultDB.WithContext(ctx)
		f := parseMetricsFilter(r)
		if strings.HasSuffix(r.URL.Path, "/overview/summary") {
			resp, err := loadMetricsOverviewSummaryData(ctx, db, f)
			if err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			writeLifecycleSuccess(r, w, http.StatusOK, resp)
			return
		}
		scopedWhere, scopedArgs := f.scopedWhere(1)
		globalWhere, globalArgs := f.baseWhere(1)

		resp := metricsOverviewResp{DeliveryFormSegments: []deliveryCycleSegmentDTO{}, Filter: f.echo(), DeliveryCycleSegments: []deliveryCycleSegmentDTO{}, DeliveryRoleSegments: []deliveryCycleSegmentDTO{}, DeliveryPrioritySegments: []deliveryCycleSegmentDTO{}, DeliveryComplexitySegments: []deliveryCycleSegmentDTO{}, NodeDwell: []nodeDwellDTO{}, NodeDwellLegacy: []nodeDwellDTO{}, QualityReview: qualityReviewMetricsDTO{CheckItemDistribution: []qualityCheckItemDistributionDTO{}}}
		sqlData, err := loadMetricsOverviewSQLData(ctx, db, f)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		resp.RequirementSummary = requirementSummaryDTO{Total: sqlData.requirementSummary.Total, Completed: sqlData.requirementSummary.Completed}
		resp.DeliveryCycleTrend = sqlData.deliveryTrend
		for i := range resp.DeliveryCycleTrend {
			resp.DeliveryCycleTrend[i].AvgDays = round2(resp.DeliveryCycleTrend[i].AvgDays)
		}
		resp.WaitingTrend = sqlData.waitingTrend
		for i := range resp.WaitingTrend {
			resp.WaitingTrend[i].AvgWaitingDays = round2(resp.WaitingTrend[i].AvgWaitingDays)
		}
		resp.NodeDwell = nodeDwellRowsToDTO(sqlData.nodeDwell)
		resp.NodeDwellLegacy = nodeDwellRowsToDTO(sqlData.nodeDwellLegacy)
		resp.SkillCoverage = sqlData.skillCoverage

		// 0) 当前空间/业务线下的全局需求总量与已完成量，不受月份和“全部/已完成”切换影响。
		// Loaded together with the other SQL aggregates above.

		// 1) 需求交付周期：需求完成时间 - 指定节点开始时间。
		{
			row := sqlData.deliveryCycle
			resp.DeliveryCycle = deliveryCycleDTO{
				Count:      row.Count,
				AvgSeconds: round2(row.Avg),
				AvgDays:    round2(row.Avg / 86400),
				P10Days:    round2(row.P10 / 86400),
				P20Days:    round2(row.P20 / 86400),
				P30Days:    round2(row.P30 / 86400),
				P40Days:    round2(row.P40 / 86400),
				P50Seconds: round2(row.P50),
				P50Days:    round2(row.P50 / 86400),
				P60Days:    round2(row.P60 / 86400),
				P70Days:    round2(row.P70 / 86400),
				P80Seconds: round2(row.P80),
				P90Seconds: round2(row.P90),
				P80Days:    round2(row.P80 / 86400),
				P90Days:    round2(row.P90 / 86400),
			}
		}

		// 1.1) 需求交付周期分层：复杂 = 排期人天不小于 10 天，或涉及至少 2 个业务方。
		{
			rows := sqlData.deliverySegments
			for _, row := range rows {
				label := "简单需求"
				if row.Segment == "complex" {
					label = "复杂需求"
				}
				resp.DeliveryCycleSegments = append(resp.DeliveryCycleSegments, deliveryCycleSegmentDTO{
					Segment:    row.Segment,
					Label:      label,
					Count:      row.Count,
					AvgSeconds: round2(row.Avg),
					AvgDays:    round2(row.Avg / 86400),
					P50Seconds: round2(row.P50),
					P50Days:    round2(row.P50 / 86400),
					P80Seconds: round2(row.P80),
					P90Seconds: round2(row.P90),
					P80Days:    round2(row.P80 / 86400),
					P90Days:    round2(row.P90 / 86400),
				})
			}
		}

		// 1.2) 研发角色交付周期分层：按需求节点下工作项负责人的有效角色去重，1 个为单一研发角色，2 个及以上为多研发角色。
		{
			rows := sqlData.deliveryRoleSegments
			for _, row := range rows {
				label := "单一研发角色"
				if row.Segment == "multi_dev_role" {
					label = "多研发角色"
				}
				resp.DeliveryRoleSegments = append(resp.DeliveryRoleSegments, deliveryCycleSegmentDTO{
					Segment:    row.Segment,
					Label:      label,
					Count:      row.Count,
					AvgSeconds: round2(row.Avg),
					AvgDays:    round2(row.Avg / 86400),
					P50Seconds: round2(row.P50),
					P50Days:    round2(row.P50 / 86400),
					P80Seconds: round2(row.P80),
					P90Seconds: round2(row.P90),
					P80Days:    round2(row.P80 / 86400),
					P90Days:    round2(row.P90 / 86400),
				})
			}
		}

		// 1.3) 需求优先级交付周期分层：复用总体交付周期的完成、异常值和阶段等待过滤口径。
		{
			rows := sqlData.deliveryPriority
			for _, row := range rows {
				resp.DeliveryPrioritySegments = append(resp.DeliveryPrioritySegments, deliveryCycleSegmentDTO{
					Segment:    row.Segment,
					Label:      row.Segment,
					Count:      row.Count,
					AvgSeconds: round2(row.Avg),
					AvgDays:    round2(row.Avg / 86400),
					P50Seconds: round2(row.P50),
					P50Days:    round2(row.P50 / 86400),
					P80Seconds: round2(row.P80),
					P90Seconds: round2(row.P90),
					P80Days:    round2(row.P80 / 86400),
					P90Days:    round2(row.P90 / 86400),
				})
			}
		}

		// 1.4) 需求复杂度交付周期分层：按信息审查确认的 L1-L4 复杂度统计。
		{
			rows := sqlData.deliveryComplexity
			for _, row := range rows {
				resp.DeliveryComplexitySegments = append(resp.DeliveryComplexitySegments, deliveryCycleSegmentDTO{
					Segment:    row.Segment,
					Label:      row.Segment,
					Count:      row.Count,
					AvgSeconds: round2(row.Avg),
					AvgDays:    round2(row.Avg / 86400),
					P50Seconds: round2(row.P50),
					P50Days:    round2(row.P50 / 86400),
					P80Seconds: round2(row.P80),
					P90Seconds: round2(row.P90),
					P80Days:    round2(row.P80 / 86400),
					P90Days:    round2(row.P90 / 86400),
				})
			}
		}
		// 需求形态：按模板快照优先识别产品需求与快速优化。
		{
			rows := sqlData.deliveryForms
			for _, row := range rows {
				resp.DeliveryFormSegments = append(resp.DeliveryFormSegments, deliveryCycleSegmentDTO{
					Segment:    row.Segment,
					Label:      row.Segment,
					Count:      row.Count,
					AvgSeconds: round2(row.Avg),
					AvgDays:    round2(row.Avg / 86400),
					P50Seconds: round2(row.P50),
					P50Days:    round2(row.P50 / 86400),
					P80Seconds: round2(row.P80),
					P90Seconds: round2(row.P90),
					P80Days:    round2(row.P80 / 86400),
					P90Days:    round2(row.P90 / 86400),
				})
			}
		}

		for i := range resp.DeliveryCycleTrend {
			resp.DeliveryCycleTrend[i].AvgDays = round2(resp.DeliveryCycleTrend[i].AvgDays)
		}

		for i := range resp.WaitingTrend {
			resp.WaitingTrend[i].AvgWaitingDays = round2(resp.WaitingTrend[i].AvgWaitingDays)
		}

		// 2) 节点停留时长：复用交付周期的有效需求母集，再由每个节点独立过滤无效样本。
		// 节点停留和 Skill 覆盖率已在并行 SQL 聚合阶段完成。

		// 3) Agent 任务成功率：当前需求状态范围下的全部 requirement_tasks（task_type=EXECUTE_SKILL）。
		{
			var row struct {
				Total     int64 `gorm:"column:total"`
				Success   int64 `gorm:"column:success"`
				Failed    int64 `gorm:"column:failed"`
				Cancelled int64 `gorm:"column:cancelled"`
				Running   int64 `gorm:"column:running"`
				Pending   int64 `gorm:"column:pending"`
			}
			taskTypePlaceholder := pgPlaceholder(len(scopedArgs) + 1)
			q := `select
				count(*) as total,
				count(*) filter (where t.status = 'success') as success,
				count(*) filter (where t.status = 'failed') as failed,
				count(*) filter (where t.status = 'cancelled') as cancelled,
				count(*) filter (where t.status = 'running') as running,
				count(*) filter (where t.status = 'pending') as pending
			from requirement_tasks t
			join requirements r on t.requirement_id = r.id
			where ` + scopedWhere + ` and t.deleted_at is null and t.task_type = ` + taskTypePlaceholder
			if err := db.Raw(q, append(scopedArgs, agentTaskType)...).Scan(&row).Error; err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			finished := row.Success + row.Failed + row.Cancelled
			other := metricsOtherTaskCount(row.Total, row.Success, row.Failed, row.Cancelled, row.Running, row.Pending)
			resp.AgentTaskSuccess = agentTaskSuccessDTO{
				Total:               row.Total,
				Success:             row.Success,
				Failed:              row.Failed,
				Cancelled:           row.Cancelled,
				Running:             row.Running,
				Pending:             row.Pending,
				Other:               other,
				Finished:            finished,
				SuccessRate:         rate(row.Success, row.Total),
				SuccessRateFinished: rate(row.Success, finished),
			}
		}

		// 4) Agent 有效覆盖率：当前需求状态范围中，有技能任务产出的 FINAL active 产物的需求 / 需求总数。
		{
			var row struct {
				Total   int64 `gorm:"column:total"`
				Covered int64 `gorm:"column:covered"`
			}
			taskTypePlaceholder := pgPlaceholder(len(scopedArgs) + 1)
			q := agentCoverageQuery(scopedWhere, taskTypePlaceholder)
			if err := db.Raw(q, append(scopedArgs, agentTaskType)...).Scan(&row).Error; err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			resp.AgentCoverage = agentCoverageDTO{
				TotalRequirements:   row.Total,
				CoveredRequirements: row.Covered,
				CoverageRate:        rate(row.Covered, row.Total),
			}
		}

		// 5) Agent 产物采纳率：当前需求状态范围中，技能任务产出的 FINAL 产物 / 该任务全部 active 产物。
		{
			var row struct {
				Total   int64 `gorm:"column:total"`
				Adopted int64 `gorm:"column:adopted"`
			}
			taskTypePlaceholder := pgPlaceholder(len(scopedArgs) + 1)
			q := `select
				count(*) as total,
				count(*) filter (where a.artifact_type = 'FINAL') as adopted
			from task_artifacts a
			join requirement_tasks t on a.task_id = t.id
			join requirements r on t.requirement_id = r.id
			where ` + scopedWhere + ` and a.deleted_at is null and a.status = 'ACTIVE' and t.deleted_at is null and t.task_type = ` + taskTypePlaceholder
			if err := db.Raw(q, append(scopedArgs, agentTaskType)...).Scan(&row).Error; err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			resp.AgentArtifactAdoption = agentArtifactAdoptionDTO{
				Total:        row.Total,
				Adopted:      row.Adopted,
				AdoptionRate: rate(row.Adopted, row.Total),
			}
		}

		// 6-8) 质量审查明细依赖 Mongo；耗时需借助 autoPassReason 排除未真正执行审查的自动通过样本。
		var qualityRequirementIDs []string
		if svcCtx.MongoDB != nil {
			var requirementRows []struct {
				ID string `gorm:"column:id"`
			}
			if err := db.Raw(`select r.id::text as id from requirements r where `+globalWhere, globalArgs...).Scan(&requirementRows).Error; err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			qualityRequirementIDs = make([]string, 0, len(requirementRows))
			for _, row := range requirementRows {
				qualityRequirementIDs = append(qualityRequirementIDs, row.ID)
			}
		}

		// 6) PRD 质量审查节点耗时：质量审查工作项完成时间 - 开始时间，排除自动通过。
		if svcCtx.MongoDB != nil {
			qualityWhere, qualityArgs := f.qualityReviewWhere(1)
			autoPassIDs, err := loadQualityReviewAutoPassWorkItemIDs(ctx, svcCtx.MongoDB, qualityRequirementIDs)
			if err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			autoPassPlaceholder := ""
			if len(autoPassIDs) > 0 {
				autoPassPlaceholder = pgPlaceholder(len(qualityArgs) + 1)
				qualityArgs = append(qualityArgs, pq.Array(autoPassIDs))
			}
			var row struct {
				Count int64   `gorm:"column:cnt"`
				Avg   float64 `gorm:"column:avg_seconds"`
				P50   float64 `gorm:"column:p50_seconds"`
				P95   float64 `gorm:"column:p95_seconds"`
			}
			if err := db.Raw(qualityReviewDurationQuery(qualityWhere, autoPassPlaceholder), qualityArgs...).Scan(&row).Error; err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			resp.QualityReview.ReviewDuration = qualityReviewDurationDTO{
				Available: true,
				Count:     row.Count, AvgSeconds: round2(row.Avg), AvgHours: round2(row.Avg / 3600),
				P50Seconds: round2(row.P50), P50Hours: round2(row.P50 / 3600),
				P95Seconds: round2(row.P95), P95Hours: round2(row.P95 / 3600),
			}
		}

		// 7-8) 时间范围内全部质量审查轮次中的 AI 建议采纳率与有效检查项分布。
		if svcCtx.MongoDB != nil {
			rounds, err := loadQualityReviewRounds(ctx, svcCtx.MongoDB, qualityRequirementIDs, f.From, f.To)
			if err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			qualitySummary := summarizeQualityReviewRounds(rounds)
			resp.QualityReview.AIMetricsAvailable = qualitySummary.AIMetricsAvailable
			resp.QualityReview.SuggestionAdoption = qualitySummary.SuggestionAdoption
			resp.QualityReview.CheckItemDistribution = qualitySummary.CheckItemDistribution
		}

		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetMetricsBusinessDeliveryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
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

		ctx := r.Context()
		db := svcCtx.DefaultDB.WithContext(ctx)
		f := parseMetricsFilter(r)
		baseWhere, baseArgs := f.baseWhere(1)
		timeWhere, timeArgs := f.where(len(baseArgs) + 1)
		queryArgs := append(append([]any{}, baseArgs...), timeArgs...)
		businessRowCondition := "true"
		if f.BusinessID != "" {
			businessPlaceholder := pgPlaceholder(len(queryArgs) + 1)
			businessRowCondition = `(bs.business_id = ` + businessPlaceholder + `
				or bs.parent_business_id = ` + businessPlaceholder + `
				or (bs.level = 'parent' and bs.business_id = (
					select coalesce(scope_business.parent_id, scope_business.id)::text
					from business scope_business
					where scope_business.id::text = ` + businessPlaceholder + ` and scope_business.deleted_at is null
				)))`
			queryArgs = append(queryArgs, f.BusinessID)
		}

		if f.SpaceID != "" {
			spacePlaceholder := pgPlaceholder(len(queryArgs) + 1)
			businessRowCondition += ` and (bs.business_id = '` + metricsUnassignedBusinessID + `' or exists (
                select 1 from business directory_business
                join space_business directory_space on directory_space.business_id = directory_business.id
                    and directory_space.deleted_at is null
                where directory_business.deleted_at is null and directory_space.space_id = ` + spacePlaceholder + `
                    and (directory_business.id::text = bs.business_id
                        or directory_business.parent_id::text = bs.business_id
                        or directory_business.id::text = bs.parent_business_id)
            ))`
			queryArgs = append(queryArgs, f.SpaceID)
		}

		var rows []businessDeliveryAggRow
		if err := db.Raw(businessDeliveryAggregateQuery(baseWhere, timeWhere, businessRowCondition, f.ExcludeDeliveryOutliers, f.OutlierRules), queryArgs...).Scan(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		writeLifecycleSuccess(r, w, http.StatusOK, businessDeliveryResp{
			Filter: f.echo(),
			Items:  mergeBusinessDeliveryAggregateRows(rows),
		})
	}
}

func GetMetricsBusinessDeliveryDetailsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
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

		f := parseMetricsFilter(r)
		selectedBusinessID := strings.TrimSpace(f.BusinessID)
		if selectedBusinessID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "businessId is required")
			return
		}
		baseFilter := f
		baseFilter.BusinessID = ""
		where, args := baseFilter.baseWhere(1)
		businessPlaceholder := pgPlaceholder(len(args) + 1)
		scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
		if scope != "completed" {
			scope = "all"
		}
		page := parseMetricsPage(r)

		var rows []struct {
			RequirementID string     `gorm:"column:requirement_id"`
			RequirementNo string     `gorm:"column:requirement_no"`
			Title         string     `gorm:"column:title"`
			ProjectName   string     `gorm:"column:project_name"`
			BusinessName  string     `gorm:"column:business_name"`
			Status        string     `gorm:"column:status"`
			DeliveryDays  *float64   `gorm:"column:delivery_days"`
			CreatedAt     time.Time  `gorm:"column:created_at"`
			CompletedAt   *time.Time `gorm:"column:completed_at"`
			ReasonCode    string     `gorm:"column:reason_code"`
			TotalCount    int64      `gorm:"column:total_count"`
		}
		queryArgs := append(append([]any{}, args...), selectedBusinessID)
		query := businessDeliveryRequirementDetailsQuery(where, businessPlaceholder, scope, page)
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(query, queryArgs...).Scan(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		items := make([]deliveryCycleDetailItemDTO, 0, len(rows))
		for _, row := range rows {
			finishTime := ""
			if row.CompletedAt != nil {
				finishTime = row.CompletedAt.Format(time.RFC3339)
			}
			var deliveryDays *float64
			if row.DeliveryDays != nil {
				deliveryDays = float64Ptr(round2(*row.DeliveryDays))
			}
			items = append(items, deliveryCycleDetailItemDTO{
				RequirementID: row.RequirementID,
				StoryID:       row.RequirementID,
				StoryKey:      row.RequirementNo,
				StoryName:     row.Title,
				StoryURL:      codriveRequirementURL(row.RequirementID),
				ProjectName:   row.ProjectName,
				BusinessName:  row.BusinessName,
				Status:        row.Status,
				DeliveryDays:  deliveryDays,
				CreateAt:      row.CreatedAt.Format(time.RFC3339),
				FinishTime:    finishTime,
				ReasonCode:    row.ReasonCode,
				Reason:        businessDeliveryRequirementIssueText(row.ReasonCode),
			})
		}
		total := 0
		if len(rows) > 0 {
			total = int(rows[0].TotalCount)
		}
		writeLifecycleSuccess(r, w, http.StatusOK, deliveryCycleDetailsResp{
			Configured: true,
			Source:     "codrive",
			Segment:    scope,
			Total:      total,
			Limit:      page.Limit,
			Offset:     page.Offset,
			HasMore:    page.Offset+len(items) < total,
			Items:      items,
		})
	}
}

func agentCoverageQuery(scopedWhere, taskTypePlaceholder string) string {
	return `select
				count(*) as total,
				count(*) filter (where
					exists (select 1 from task_artifacts a
						join requirement_tasks t on a.task_id = t.id
						where t.requirement_id = r.id
							and t.deleted_at is null
							and t.task_type = ` + taskTypePlaceholder + `
							and a.deleted_at is null
							and a.status = 'ACTIVE'
							and a.artifact_type = 'FINAL')
			) as covered
			from requirements r
			where ` + scopedWhere
}

func GetDeliveryCycleDetailsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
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

		period, bucket := r.URL.Query().Get("trendPeriod"), r.URL.Query().Get("trendBucket")
		f := parseMetricsFilter(r)
		detailFilter := f
		if period == "week" {
			// A weekly trend point represents its complete natural week, so its
			// drill-down must not be clipped by the page's partial date range.
			detailFilter.From = nil
			detailFilter.To = nil
		}
		where, args := detailFilter.where(1)
		if period != "" || bucket != "" {
			if period != "month" && period != "week" {
				writeLifecycleError(r, w, http.StatusBadRequest, "invalid trend period")
				return
			}
			location := time.FixedZone("Asia/Shanghai", 8*60*60)
			start, err := time.ParseInLocation("2006-01-02", bucket, location)
			if err != nil || (period == "month" && start.Day() != 1) || (period == "week" && start.Weekday() != time.Monday) {
				writeLifecycleError(r, w, http.StatusBadRequest, "invalid trend bucket")
				return
			}
			end := start.AddDate(0, 0, 7)
			if period == "month" {
				end = start.AddDate(0, 1, 0)
			}
			where += " and r.completed_at >= " + pgPlaceholder(len(args)+1) + " and r.completed_at < " + pgPlaceholder(len(args)+2)
			args = append(args, start, end)
		}

		segment := normalizeDeliveryCycleSegment(r.URL.Query().Get("segment"))
		page := parseMetricsPage(r)

		var rows []struct {
			DeliveryStartedAt    *time.Time `gorm:"column:delivery_started_at"`
			RequirementID        string     `gorm:"column:requirement_id"`
			RequirementNo        string     `gorm:"column:requirement_no"`
			Title                string     `gorm:"column:title"`
			ProjectName          string     `gorm:"column:project_name"`
			BusinessName         string     `gorm:"column:business_name"`
			Iteration            string     `gorm:"column:iteration"`
			AllWorkDays          float64    `gorm:"column:all_work_days"`
			DevelopmentRoleCount int        `gorm:"column:development_role_count"`
			DevelopmentRoles     string     `gorm:"column:development_roles"`
			Segment              string     `gorm:"column:segment"`
			DeliveryDays         float64    `gorm:"column:delivery_days"`
			CreatedAt            time.Time  `gorm:"column:created_at"`
			CompletedAt          time.Time  `gorm:"column:completed_at"`
			TotalCount           int64      `gorm:"column:total_count"`
		}
		q := deliveryCycleDetailsQuery(where, segment, len(args)+1, f.ExcludeDeliveryOutliers, page, f.OutlierRules)
		queryArgs := append([]any{}, args...)
		if segment != "" {
			queryArgs = append(queryArgs, segment)
		}
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(q, queryArgs...).Scan(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		items := make([]deliveryCycleDetailItemDTO, 0, len(rows))
		for _, row := range rows {
			items = append(items, deliveryCycleDetailItemDTO{
				DeliveryStartedAt:    formatMetricsOptionalTime(row.DeliveryStartedAt),
				RequirementID:        row.RequirementID,
				StoryID:              row.RequirementID,
				StoryKey:             row.RequirementNo,
				StoryName:            row.Title,
				StoryURL:             codriveRequirementURL(row.RequirementID),
				ProjectName:          row.ProjectName,
				BusinessName:         row.BusinessName,
				Iteration:            row.Iteration,
				AllWorkDays:          round2(row.AllWorkDays),
				DevelopmentRoleCount: row.DevelopmentRoleCount,
				DevelopmentRoles:     row.DevelopmentRoles,
				Segment:              row.Segment,
				DeliveryDays:         float64Ptr(round2(row.DeliveryDays)),
				CreateAt:             row.CreatedAt.Format(time.RFC3339),
				FinishTime:           row.CompletedAt.Format(time.RFC3339),
			})
		}
		total := 0
		if len(rows) > 0 {
			total = int(rows[0].TotalCount)
		}
		resp := deliveryCycleDetailsResp{
			Configured: true,
			Source:     "codrive",
			Segment:    displayDeliveryCycleSegment(segment),
			Total:      total,
			Limit:      page.Limit,
			Offset:     page.Offset,
			HasMore:    page.Offset+len(items) < total,
			Items:      items,
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetNodeDwellDetailsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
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

		nodeCode := strings.TrimSpace(r.URL.Query().Get("nodeCode"))
		nodeTitle := ""
		for _, stage := range nodeDwellStages {
			if stage.Code == nodeCode {
				nodeTitle = stage.Label
				break
			}
		}
		if nodeTitle == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid nodeCode")
			return
		}
		scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
		if scope == "" {
			scope = "included"
		}
		if scope != "all" && scope != "included" && scope != "excluded" {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid scope")
			return
		}
		mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
		if mode == "" {
			mode = "latest"
		}
		if mode != "latest" && mode != "legacy" {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mode")
			return
		}

		f := parseMetricsFilter(r)
		where, args := f.where(1)
		if mode == "legacy" {
			where, args = f.scopedWhere(1)
		}
		page := parseMetricsPage(r)
		var rows []struct {
			RequirementID           string     `gorm:"column:requirement_id"`
			RequirementNo           string     `gorm:"column:requirement_no"`
			Title                   string     `gorm:"column:title"`
			ProjectName             string     `gorm:"column:project_name"`
			BusinessName            string     `gorm:"column:business_name"`
			Status                  string     `gorm:"column:status"`
			CreatedAt               time.Time  `gorm:"column:created_at"`
			CompletedAt             *time.Time `gorm:"column:completed_at"`
			DwellSeconds            *float64   `gorm:"column:dwell_seconds"`
			ExecutionSeconds        *float64   `gorm:"column:execution_seconds"`
			WaitingSeconds          *float64   `gorm:"column:waiting_seconds"`
			PreviousNodeCompletedAt *time.Time `gorm:"column:previous_node_completed_at"`
			NodeStartedAt           *time.Time `gorm:"column:node_started_at"`
			NodeCompletedAt         *time.Time `gorm:"column:node_completed_at"`
			ReasonCode              string     `gorm:"column:reason_code"`
			TotalCount              int64      `gorm:"column:total_count"`
		}
		q := nodeDwellDetailsQuery(where, nodeCode, scope, mode, len(args)+1, f.ExcludeDeliveryOutliers, page, f.OutlierRules)
		if mode == "latest" && scope == "included" {
			q = nodeDwellAdditiveDetailsQuery(where, nodeCode, len(args)+1, f.ExcludeDeliveryOutliers, page, f.OutlierRules)
		}
		queryArgs := append(append([]any{}, args...), nodeCode)
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(q, queryArgs...).Scan(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		items := make([]deliveryCycleDetailItemDTO, 0, len(rows))
		for _, row := range rows {
			var dwellDays, executionDays, waitingDays *float64
			if row.DwellSeconds != nil {
				dwellDays = float64Ptr(round2(*row.DwellSeconds / 86400))
			}
			if row.ExecutionSeconds != nil {
				executionDays = float64Ptr(round2(*row.ExecutionSeconds / 86400))
			}
			if row.WaitingSeconds != nil {
				waitingDays = float64Ptr(round2(*row.WaitingSeconds / 86400))
			}
			finishTime := ""
			if row.CompletedAt != nil {
				finishTime = row.CompletedAt.Format(time.RFC3339)
			}
			previousNodeCompletedAt := ""
			if row.PreviousNodeCompletedAt != nil {
				previousNodeCompletedAt = row.PreviousNodeCompletedAt.Format(time.RFC3339)
			}
			nodeStartedAt := ""
			if row.NodeStartedAt != nil {
				nodeStartedAt = row.NodeStartedAt.Format(time.RFC3339)
			}
			nodeCompletedAt := ""
			if row.NodeCompletedAt != nil {
				nodeCompletedAt = row.NodeCompletedAt.Format(time.RFC3339)
			}
			items = append(items, deliveryCycleDetailItemDTO{
				RequirementID:           row.RequirementID,
				StoryID:                 row.RequirementID,
				StoryKey:                row.RequirementNo,
				StoryName:               row.Title,
				StoryURL:                codriveRequirementURL(row.RequirementID),
				ProjectName:             row.ProjectName,
				BusinessName:            row.BusinessName,
				Segment:                 scope,
				CreateAt:                row.CreatedAt.Format(time.RFC3339),
				FinishTime:              finishTime,
				ReasonCode:              row.ReasonCode,
				Reason:                  nodeDwellExclusionReason(row.ReasonCode, f.OutlierRules),
				Status:                  row.Status,
				NodeCode:                nodeCode,
				NodeTitle:               nodeTitle,
				DwellDays:               dwellDays,
				ExecutionDays:           executionDays,
				WaitingDays:             waitingDays,
				PreviousNodeCompletedAt: previousNodeCompletedAt,
				NodeStartedAt:           nodeStartedAt,
				NodeCompletedAt:         nodeCompletedAt,
			})
		}
		total := 0
		if len(rows) > 0 {
			total = int(rows[0].TotalCount)
		}
		writeLifecycleSuccess(r, w, http.StatusOK, deliveryCycleDetailsResp{
			Configured: true,
			Source:     "node",
			Segment:    scope,
			Total:      total,
			Limit:      page.Limit,
			Offset:     page.Offset,
			HasMore:    page.Offset+len(items) < total,
			Items:      items,
		})
	}
}

func nodeDwellExclusionReason(code string, rules ...deliveryOutlierRules) string {
	limits := effectiveDeliveryOutlierRules(rules...)
	switch code {
	case "node_missing_or_incomplete":
		return "节点未完成，或缺少可用于计算的有效时间"
	case "node_not_created":
		return "需求未创建该节点"
	case "node_not_completed":
		return "节点尚未完成或缺少节点完成时间"
	case "previous_node_completion_missing":
		return "缺少上一节点完成时间，无法计算节点总耗时"
	case "node_start_missing":
		return "缺少节点开始时间，无法计算执行耗时"
	case "node_time_invalid":
		return "节点时间无效或存在时间倒挂"
	case "delivery_cycle_out_of_range":
		return fmt.Sprintf("需求交付周期不在 %g–%g 天有效范围内", limits.MinDays, limits.MaxDays)
	case "node_dwell_too_short":
		return "节点总耗时小于 0.1 天"
	case "node_wait_too_long":
		return fmt.Sprintf("节点等待时长大于 %g 天", limits.StageWaitDays)
	default:
		return ""
	}
}

func GetDeliveryCycleExclusionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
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

		f := parseMetricsFilter(r)
		where, args := f.exclusionWhere(1)
		page := parseMetricsPage(r)

		var rows []struct {
			DeliveryStartedAt *time.Time `gorm:"column:delivery_started_at"`
			RequirementID     string     `gorm:"column:requirement_id"`
			RequirementNo     string     `gorm:"column:requirement_no"`
			Title             string     `gorm:"column:title"`
			ProjectName       string     `gorm:"column:project_name"`
			BusinessName      string     `gorm:"column:business_name"`
			Iteration         string     `gorm:"column:iteration"`
			AllWorkDays       float64    `gorm:"column:all_work_days"`
			Segment           string     `gorm:"column:segment"`
			DeliveryDays      *float64   `gorm:"column:delivery_days"`
			CreatedAt         time.Time  `gorm:"column:created_at"`
			CompletedAt       *time.Time `gorm:"column:completed_at"`
			ReasonCode        string     `gorm:"column:reason_code"`
			TotalCount        int64      `gorm:"column:total_count"`
		}
		q := deliveryCycleExclusionsQuery(where, f.ExcludeDeliveryOutliers, page, f.OutlierRules)
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Raw(q, args...).Scan(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		items := make([]deliveryCycleDetailItemDTO, 0, len(rows))
		for _, row := range rows {
			finishTime := ""
			if row.CompletedAt != nil {
				finishTime = row.CompletedAt.Format(time.RFC3339)
			}
			var deliveryDays *float64
			if row.DeliveryDays != nil {
				deliveryDays = float64Ptr(round2(*row.DeliveryDays))
			}
			items = append(items, deliveryCycleDetailItemDTO{
				DeliveryStartedAt: formatMetricsOptionalTime(row.DeliveryStartedAt),
				RequirementID:     row.RequirementID,
				StoryID:           row.RequirementID,
				StoryKey:          row.RequirementNo,
				StoryName:         row.Title,
				StoryURL:          codriveRequirementURL(row.RequirementID),
				ProjectName:       row.ProjectName,
				BusinessName:      row.BusinessName,
				Iteration:         row.Iteration,
				AllWorkDays:       round2(row.AllWorkDays),
				Segment:           row.Segment,
				DeliveryDays:      deliveryDays,
				CreateAt:          row.CreatedAt.Format(time.RFC3339),
				FinishTime:        finishTime,
				ReasonCode:        row.ReasonCode,
				Reason:            deliveryCycleExclusionReasonText(row.ReasonCode, f.OutlierRules),
			})
		}
		total := 0
		if len(rows) > 0 {
			total = int(rows[0].TotalCount)
		}
		writeLifecycleSuccess(r, w, http.StatusOK, deliveryCycleDetailsResp{
			Configured: true,
			Source:     "codrive",
			Segment:    "未纳入计算",
			Total:      total,
			Limit:      page.Limit,
			Offset:     page.Offset,
			HasMore:    page.Offset+len(items) < total,
			Items:      items,
		})
	}
}

func codriveRequirementURL(requirementID string) string {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return ""
	}
	return "/project-space/requirements/" + url.PathEscape(requirementID)
}

// Delivery results use the actual requirement completion and the designated node start.
// Creation currently persists PRODUCT even for quick templates, so snapshot wins.
// Node codes are template-local: research_1 means design in PRODUCT but development in QUICK_OPT.
// Match the business node title, with the legacy P3/V3 cards as explicit equivalents.
const deliveryCycleNodeStarts = `min(n.started_at) filter (
    where trim(n.title) in ('需求设计', '需求方案设计') or n.node_code = 'P3'
) as design_started_at,
min(n.started_at) filter (
    where trim(n.title) in ('需求开发', '开发联调') or n.node_code = 'V3'
) as development_started_at`

const deliveryFormExpr = `(case
    when trim(r.template_name_snapshot) in ('快速优化', '快速优化需求', '快速需求') then 'quick_opt'
    when trim(r.template_name_snapshot) in ('产品需求', '产研需求') then 'product'
    when r.requirement_type = 'QUICK_OPT' then 'quick_opt'
    when r.requirement_type = 'PRODUCT' then 'product'
    else null end)`

const deliveryCycleStartExpr = `(case
    when trim(r.template_name_snapshot) in ('快速优化', '快速优化需求', '快速需求') then node_span.development_started_at
    when trim(r.template_name_snapshot) in ('产品需求', '产研需求') then node_span.design_started_at
    when r.requirement_type = 'QUICK_OPT' then node_span.development_started_at
    when r.requirement_type = 'PRODUCT' then node_span.design_started_at
    else null end)`

const deliveryCycleSecondsExpr = `extract(epoch from (r.completed_at - ` + deliveryCycleStartExpr + `))`
const deliveryCycleValidCondition = deliveryCycleStartExpr + ` is not null and r.completed_at >= ` + deliveryCycleStartExpr

// deliveryCycleSharedAggregatesQuery computes the four metrics that only differ
// by their grouping dimension from one materialized delivery-cycle sample set.
// This avoids rebuilding scoped_requirements, node_span, and stage-wait CTEs
// four times for every overview request.
func deliveryCycleSharedAggregatesQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	outlierCondition := deliveryCycleOutlierWhere(excludeOutliers, rules...)
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, base as materialized (
		select
			coalesce(nullif(upper(trim(r.priority)), ''), '未设置') as priority_segment,
			` + deliveryComplexityExpr + ` as complexity_segment,
			` + deliveryFormExpr + ` as form_segment,
			` + deliveryCycleSecondsExpr + ` as cycle_seconds
		from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		where true` + outlierCondition + `
	)
	select 'overall' as metric, 'all' as segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.1) within group (order by cycle_seconds), 0) as p10_seconds,
		coalesce(percentile_cont(0.2) within group (order by cycle_seconds), 0) as p20_seconds,
		coalesce(percentile_cont(0.3) within group (order by cycle_seconds), 0) as p30_seconds,
		coalesce(percentile_cont(0.4) within group (order by cycle_seconds), 0) as p40_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.6) within group (order by cycle_seconds), 0) as p60_seconds,
		coalesce(percentile_cont(0.7) within group (order by cycle_seconds), 0) as p70_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	union all
	select 'priority' as metric, priority_segment as segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.1) within group (order by cycle_seconds), 0) as p10_seconds,
		coalesce(percentile_cont(0.2) within group (order by cycle_seconds), 0) as p20_seconds,
		coalesce(percentile_cont(0.3) within group (order by cycle_seconds), 0) as p30_seconds,
		coalesce(percentile_cont(0.4) within group (order by cycle_seconds), 0) as p40_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.6) within group (order by cycle_seconds), 0) as p60_seconds,
		coalesce(percentile_cont(0.7) within group (order by cycle_seconds), 0) as p70_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	group by priority_segment
	union all
	select 'complexity' as metric, complexity_segment as segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.1) within group (order by cycle_seconds), 0) as p10_seconds,
		coalesce(percentile_cont(0.2) within group (order by cycle_seconds), 0) as p20_seconds,
		coalesce(percentile_cont(0.3) within group (order by cycle_seconds), 0) as p30_seconds,
		coalesce(percentile_cont(0.4) within group (order by cycle_seconds), 0) as p40_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.6) within group (order by cycle_seconds), 0) as p60_seconds,
		coalesce(percentile_cont(0.7) within group (order by cycle_seconds), 0) as p70_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	group by complexity_segment
	union all
	select 'form' as metric, form_segment as segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.1) within group (order by cycle_seconds), 0) as p10_seconds,
		coalesce(percentile_cont(0.2) within group (order by cycle_seconds), 0) as p20_seconds,
		coalesce(percentile_cont(0.3) within group (order by cycle_seconds), 0) as p30_seconds,
		coalesce(percentile_cont(0.4) within group (order by cycle_seconds), 0) as p40_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.6) within group (order by cycle_seconds), 0) as p60_seconds,
		coalesce(percentile_cont(0.7) within group (order by cycle_seconds), 0) as p70_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	group by form_segment`
}

func deliveryCycleOverviewQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	return `with scoped_requirements as (
				select r.*
				from requirements r
				where ` + completedRequirementsWhere(where) + `
			), node_span as (
				select
					n.requirement_id,
					` + deliveryCycleNodeStarts + `
				from requirement_nodes n
				join scoped_requirements sr on sr.id = n.requirement_id
				where n.deleted_at is null
				group by n.requirement_id
			)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `
			select
				count(*) as cnt,
				coalesce(avg(` + deliveryCycleSecondsExpr + `), 0) as avg_seconds,
				coalesce(percentile_cont(0.5) within group (order by ` + deliveryCycleSecondsExpr + `), 0) as p50_seconds,
				coalesce(percentile_cont(0.8) within group (order by ` + deliveryCycleSecondsExpr + `), 0) as p80_seconds,
				coalesce(percentile_cont(0.9) within group (order by ` + deliveryCycleSecondsExpr + `), 0) as p90_seconds
			from scoped_requirements r
			left join node_span on node_span.requirement_id = r.id
			where ` + deliveryCyclePostScopeWhere(excludeOutliers, rules...)
}

func completedRequirementsWhere(where string) string {
	return where + ` and r.status = 'DONE' and r.completed_at is not null`
}

func deliveryCycleRequirementsWhere(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	if !excludeOutliers {
		return completedRequirementsWhere(where) + ` and ` + deliveryCycleValidCondition
	}
	return completedRequirementsWhere(where) + ` and ` + deliveryCycleValidCondition + ` and ` + deliveryCycleBoundsCondition(rules...)
}

// deliveryCyclePostScopeWhere is used by queries that already narrowed the
// requirements table by space/project/time and completion status in a CTE.
// Keeping the outlier predicate outside that CTE lets it use the aggregated
// designated node start without scanning nodes for unrelated requirements.
func deliveryCyclePostScopeWhere(excludeOutliers bool, rules ...deliveryOutlierRules) string {
	if !excludeOutliers {
		return deliveryCycleValidCondition
	}
	return deliveryCycleValidCondition + ` and ` + deliveryCycleBoundsCondition(rules...) + deliveryStageWaitExclusionWhere("r", true)
}

func deliveryCycleBoundsCondition(rules ...deliveryOutlierRules) string {
	limits := effectiveDeliveryOutlierRules(rules...)
	return fmt.Sprintf(
		deliveryCycleSecondsExpr+` between %s and %s`,
		formatOutlierNumber(limits.minSeconds()),
		formatOutlierNumber(limits.maxSeconds()),
	)
}

// deliveryStageWaitCTEs excludes requirements whose accumulated waiting (cycle minus
// clipped execution) exceeds the threshold in any core stage. Development uses
// UI design (falling back to solution design), and testing uses development.
func deliveryStageWaitCTEs(requirementScope string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	limits := effectiveDeliveryOutlierRules(rules...)
	if !excludeOutliers {
		return ""
	}
	stageExpr := metricsNodeStageCase("ordered_delivery_node")
	rawStageExpr := metricsNodeStageCase("n")
	previousCompletionExpr := nodeDwellPreviousCompletionExpr(stageExpr, "ordered_delivery_node.adjacent_previous_completed_at", "delivery_stage_completion")
	return nodeDwellStageCompletionCTEs(requirementScope, "delivery") + `, ordered_delivery_nodes_with_adjacent as (
		select
			n.requirement_id,
			n.node_code,
			n.title,
			n.status,
			n.started_at,
			n.completed_at,
			lag(n.completed_at) over (
				partition by n.requirement_id
				order by coalesce(phase.phase_order, 9223372036854775807), n.sort_order, n.id
			) as adjacent_previous_completed_at,
			row_number() over (
				partition by n.requirement_id, (` + rawStageExpr + `)
				order by n.completed_at desc nulls last, coalesce(phase.phase_order, -1) desc, n.sort_order desc, n.id desc
			) as stage_completion_rank
		from requirement_nodes n
		join ` + requirementScope + ` delivery_scope on delivery_scope.id = n.requirement_id
		left join requirement_phases phase
			on phase.id = n.requirement_phase_id and phase.deleted_at is null
		where n.deleted_at is null
	), ordered_delivery_nodes as (
		select ordered_delivery_node.*,
			` + previousCompletionExpr + ` as previous_completed_at
		from ordered_delivery_nodes_with_adjacent ordered_delivery_node
		left join delivery_stage_completion
			on delivery_stage_completion.requirement_id = ordered_delivery_node.requirement_id
	), abnormal_delivery_stage_waits as (
		select distinct ordered_delivery_node.requirement_id
		from ordered_delivery_nodes ordered_delivery_node
		where ordered_delivery_node.status = 'done'
			and ordered_delivery_node.previous_completed_at is not null
			and ordered_delivery_node.completed_at is not null
			and ordered_delivery_node.completed_at > ordered_delivery_node.previous_completed_at
			and (` + stageExpr + `) is not null
			and ((` + stageExpr + `) not in ('development', 'testing') or ordered_delivery_node.stage_completion_rank = 1)
		group by ordered_delivery_node.requirement_id, (` + stageExpr + `)
		having sum(greatest(interval '0',
			least(coalesce(ordered_delivery_node.started_at, ordered_delivery_node.completed_at), ordered_delivery_node.completed_at)
			- ordered_delivery_node.previous_completed_at)) > interval '` + formatOutlierNumber(limits.StageWaitDays) + ` days'
	)`
}

func nodeDwellStageCompletionCTEs(requirementScope, prefix string) string {
	stageExpr := metricsNodeStageCase("n")
	mappedName := "mapped_node_completions"
	completionName := "stage_completion"
	if prefix != "" {
		mappedName = prefix + "_" + mappedName
		completionName = prefix + "_" + completionName
	}
	return `, ` + mappedName + ` as (
		select n.requirement_id, ` + stageExpr + ` as node_code, n.completed_at
		from requirement_nodes n
		join ` + requirementScope + ` stage_scope on stage_scope.id = n.requirement_id
		where n.deleted_at is null and n.status = 'done' and n.completed_at is not null
			and (` + stageExpr + `) is not null
	), ` + completionName + ` as (
		select requirement_id,
			max(completed_at) filter (where node_code = 'solution_design') as solution_design_completed_at,
			max(completed_at) filter (where node_code = 'ui_design') as ui_design_completed_at,
			max(completed_at) filter (where node_code = 'development') as development_completed_at
		from ` + mappedName + `
		group by requirement_id
	)`
}

func nodeDwellPreviousCompletionExpr(stageExpr, adjacentExpr, completionAlias string) string {
	return `case
		when (` + stageExpr + `) = 'development' then coalesce(` + completionAlias + `.ui_design_completed_at, ` + completionAlias + `.solution_design_completed_at, ` + adjacentExpr + `)
		when (` + stageExpr + `) = 'testing' then ` + completionAlias + `.development_completed_at
		else ` + adjacentExpr + `
	end`
}

func deliveryStageWaitExclusionWhere(requirementAlias string, excludeOutliers bool) string {
	if !excludeOutliers {
		return ""
	}
	return `
			and not exists (
				select 1
				from abnormal_delivery_stage_waits abnormal_wait
				where abnormal_wait.requirement_id = ` + requirementAlias + `.id
			)`
}

// Node codes are template-local (e.g. QUICK_OPT research_1 is development).
// Use business titles first, with historical card codes as fallback for all metrics.
func metricsNodeStageCase(alias string) string {
	return `case
 when trim(` + alias + `.title) in ('需求方案设计','需求设计') then 'solution_design'
 when trim(` + alias + `.title) in ('UI设计','UI 设计') then 'ui_design'
 when trim(` + alias + `.title) in ('需求开发','开发联调') then 'development'
 when trim(` + alias + `.title) in ('需求测试','测试验证') then 'testing'
 when trim(` + alias + `.title) = '需求验收' then 'acceptance'
 when trim(` + alias + `.title) in ('需求发布','生产发布') then 'release'
 when trim(` + alias + `.title) = '线上验收' then 'online_acceptance'
 else ` + nodeDwellStageCase(alias+".node_code") + ` end`
}

func nodeDwellStageCase(column string) string {
	var b strings.Builder
	b.WriteString("case")
	// 新版生命周期编码不是系列前缀，必须优先按完整编码映射。
	for _, stage := range nodeDwellStages {
		for _, code := range stage.Aliases {
			b.WriteString(" when ")
			b.WriteString(column)
			b.WriteString(" = '")
			b.WriteString(code)
			b.WriteString("' then '")
			b.WriteString(stage.Code)
			b.WriteString("'")
		}
	}
	for _, stage := range nodeDwellStages {
		if stage.Prefix == "" {
			continue
		}
		b.WriteString(" when upper(left(")
		b.WriteString(column)
		b.WriteString(", 1)) = '")
		b.WriteString(stage.Prefix)
		b.WriteString("' then '")
		b.WriteString(stage.Code)
		b.WriteString("'")
	}
	b.WriteString(" end")
	return b.String()
}

func nodeDwellStageCatalogValues() string {
	values := make([]string, 0, len(nodeDwellStages))
	for index, stage := range nodeDwellStages {
		values = append(values, fmt.Sprintf("(%d, '%s')", index+1, stage.Code))
	}
	return strings.Join(values, ", ")
}

func nodeDwellSampleBoundsJoinWhere(sampleAlias string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	limits := effectiveDeliveryOutlierRules(rules...)
	if !excludeOutliers {
		return ""
	}
	return fmt.Sprintf(
		` and %s.dwell_seconds >= %s and %s.waiting_seconds <= %s`,
		sampleAlias,
		strconv.Itoa(nodeDwellMinSeconds),
		sampleAlias,
		formatOutlierNumber(limits.stageWaitSeconds()),
	)
}

func nodeDwellSamplesCTE(where string, excludeDeliveryOutliers bool, rules ...deliveryOutlierRules) string {
	stageExpr := metricsNodeStageCase("n")
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeDeliveryOutliers, rules...) + `, valid_delivery_requirements as (
		select r.*
		from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		where ` + deliveryCyclePostScopeWhere(excludeDeliveryOutliers, rules...) + `
			and (` + deliveryFormExpr + `) = 'product'
	), stage_catalog(stage_order, node_code) as (
		values ` + nodeDwellStageCatalogValues() + `
	), stage_completion as (
		select r.id as requirement_id, r.completed_at as requirement_completed_at,
			` + deliveryCycleStartExpr + ` as delivery_started_at,
			stage.stage_order, stage.node_code,
			max(n.completed_at) filter (where (` + stageExpr + `) = stage.node_code) as stage_completed_at
		from valid_delivery_requirements r
		left join node_span on node_span.requirement_id = r.id
		cross join stage_catalog stage
		left join requirement_nodes n on n.requirement_id = r.id and n.deleted_at is null and n.status = 'done' and n.completed_at is not null
		group by r.id, r.completed_at, node_span.design_started_at, node_span.development_started_at, r.template_name_snapshot, r.requirement_type, stage.stage_order, stage.node_code
	), filled_stage_completion as (
		select stage_completion.*,
			case
				when stage_order = (select max(stage_order) from stage_catalog) then requirement_completed_at
				else coalesce(stage_completed_at,
					max(stage_completed_at) over (partition by requirement_id order by stage_order rows between unbounded preceding and 1 preceding),
					delivery_started_at)
			end as effective_stage_end
		from stage_completion
	), monotonic_stage_completion as (
		select filled_stage_completion.*,
			max(effective_stage_end) over (partition by requirement_id order by stage_order rows between unbounded preceding and current row) as monotonic_stage_end
		from filled_stage_completion
	), stage_intervals as (
		select monotonic_stage_completion.*,
			greatest(delivery_started_at, coalesce(lag(monotonic_stage_end) over (partition by requirement_id order by stage_order), delivery_started_at)) as stage_start,
			least(requirement_completed_at, monotonic_stage_end) as stage_end
		from monotonic_stage_completion
	), node_execution as (
		select stage_intervals.requirement_id, stage_intervals.node_code,
			sum(case
				when n.started_at is null or n.completed_at is null or n.completed_at <= n.started_at then 0
				when least(n.completed_at, stage_intervals.stage_end) <= greatest(n.started_at, stage_intervals.stage_start) then 0
				else extract(epoch from (least(n.completed_at, stage_intervals.stage_end) - greatest(n.started_at, stage_intervals.stage_start)))
			end) as execution_seconds
		from stage_intervals
		left join requirement_nodes n on n.requirement_id = stage_intervals.requirement_id and n.deleted_at is null and n.status = 'done' and (` + stageExpr + `) = stage_intervals.node_code
		group by stage_intervals.requirement_id, stage_intervals.node_code
	), requirement_stage_samples as (
		select stage_intervals.requirement_id, stage_intervals.node_code,
			greatest(0, extract(epoch from (stage_end - stage_start))) as dwell_seconds,
			least(greatest(0, extract(epoch from (stage_end - stage_start))), coalesce(node_execution.execution_seconds, 0)) as execution_seconds,
			greatest(0, extract(epoch from (stage_end - stage_start))) - least(greatest(0, extract(epoch from (stage_end - stage_start))), coalesce(node_execution.execution_seconds, 0)) as waiting_seconds,
			stage_start as previous_node_completed_at,
			stage_end as node_completed_at
		from stage_intervals
		left join node_execution on node_execution.requirement_id = stage_intervals.requirement_id and node_execution.node_code = stage_intervals.node_code
	)`
}

func nodeDwellAdditiveDetailsQuery(where, nodeCode string, startIndex int, excludeDeliveryOutliers bool, page metricsPage, rules ...deliveryOutlierRules) string {
	placeholder := pgPlaceholder(startIndex)
	return nodeDwellSamplesCTE(where, excludeDeliveryOutliers, rules...) + `
	select r.id::text as requirement_id, r.requirement_no, r.title,
		coalesce(p.name, '') as project_name, coalesce(b.name, '') as business_name,
		r.status, r.created_at, r.completed_at,
		sample.dwell_seconds, sample.execution_seconds, sample.waiting_seconds,
		sample.previous_node_completed_at, null::timestamptz as node_started_at, sample.node_completed_at,
		true as included, '' as reason_code, count(*) over() as total_count
	from valid_delivery_requirements r
	join requirement_stage_samples sample on sample.requirement_id = r.id and sample.node_code = ` + placeholder + `
	left join projects p on p.id = r.project_id
	left join business b on b.id = coalesce(r.lead_business_id, p.lead_business_id) and b.deleted_at is null
	order by sample.dwell_seconds desc, r.created_at desc
	limit ` + strconv.Itoa(page.Limit) + ` offset ` + strconv.Itoa(page.Offset)
}

func nodeDwellAggregateQuery(where string, excludeDeliveryOutliers bool, rules ...deliveryOutlierRules) string {
	return nodeDwellSamplesCTE(where, excludeDeliveryOutliers, rules...) + `
	select
		stage.node_code,
		count(valid_requirement.id) as scope_count,
		count(requirement_stage_sample.requirement_id) as cnt,
		count(valid_requirement.id) - count(requirement_stage_sample.requirement_id) as excluded_count,
		coalesce(avg(requirement_stage_sample.dwell_seconds), 0) as avg_seconds,
		coalesce(avg(requirement_stage_sample.execution_seconds), 0) as avg_execution_seconds,
		coalesce(avg(requirement_stage_sample.waiting_seconds), 0) as avg_waiting_seconds,
		coalesce(percentile_cont(0.5) within group (order by requirement_stage_sample.dwell_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.9) within group (order by requirement_stage_sample.dwell_seconds), 0) as p90_seconds
	from valid_delivery_requirements valid_requirement
	cross join stage_catalog stage
	left join requirement_stage_samples requirement_stage_sample
		on requirement_stage_sample.requirement_id = valid_requirement.id
		and requirement_stage_sample.node_code = stage.node_code
	group by stage.node_code`
}

func nodeDwellLegacyAggregateQuery(scopedWhere string, excludeDeliveryOutliers bool, rules ...deliveryOutlierRules) string {
	stageExpr := metricsNodeStageCase("n")
	outlierCondition := ""
	if excludeDeliveryOutliers {
		outlierCondition = `
			and ` + deliveryCycleBoundsCondition(rules...)
	}
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + scopedWhere + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	), node_intervals as (
		select
			n.requirement_id,
			` + stageExpr + ` as node_code,
			extract(epoch from (n.completed_at - n.started_at)) as dwell_seconds
		from requirement_nodes n
		join scoped_requirements r on n.requirement_id = r.id
		left join node_span on node_span.requirement_id = r.id
		where n.deleted_at is null and n.status = 'done'
			and n.started_at is not null and n.completed_at is not null
			and n.completed_at > n.started_at
			and (` + stageExpr + `) is not null` + outlierCondition + `
	), requirement_stage_samples as (
		select requirement_id, node_code, sum(dwell_seconds) as dwell_seconds
		from node_intervals
		group by requirement_id, node_code
	)
	select
		node_code,
		(select count(*) from scoped_requirements) as scope_count,
		count(*) as cnt,
		(select count(*) from scoped_requirements) - count(*) as excluded_count,
		coalesce(avg(dwell_seconds), 0) as avg_seconds,
		coalesce(avg(dwell_seconds), 0) as avg_execution_seconds,
		0::numeric as avg_waiting_seconds,
		coalesce(percentile_cont(0.5) within group (order by dwell_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.9) within group (order by dwell_seconds), 0) as p90_seconds
	from requirement_stage_samples
	group by node_code`
}

func nodeDwellDetailsQuery(where, nodeCode, scope, mode string, startIndex int, excludeOutliers bool, page metricsPage, rules ...deliveryOutlierRules) string {
	limits := effectiveDeliveryOutlierRules(rules...)
	_ = nodeCode // 节点值由调用方校验，并通过 startIndex 对应的参数绑定。
	nodePlaceholder := pgPlaceholder(startIndex)
	scopeWhere := ""
	switch scope {
	case "included":
		scopeWhere = "where included"
	case "excluded":
		scopeWhere = "where not included"
	}

	stageExpr := metricsNodeStageCase("ordered_node")
	rawStageExpr := metricsNodeStageCase("n")
	previousCompletionExpr := nodeDwellPreviousCompletionExpr(stageExpr, "ordered_node.adjacent_previous_completed_at", "stage_completion")
	cte := `with scoped_requirements as (
		select r.* from requirements r where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select n.requirement_id, ` + deliveryCycleNodeStarts + `
		from requirement_nodes n join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, valid_delivery_requirements as (
		select r.* from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		where ` + deliveryCyclePostScopeWhere(excludeOutliers, rules...) + `
	)` + nodeDwellStageCompletionCTEs("valid_delivery_requirements", "") + `, ordered_nodes_with_adjacent as (
		select n.requirement_id, n.node_code, n.title, n.status, n.started_at, n.completed_at,
			lag(n.completed_at) over (partition by n.requirement_id order by coalesce(phase.phase_order, 9223372036854775807), n.sort_order, n.id) as adjacent_previous_completed_at,
			row_number() over (
				partition by n.requirement_id, (` + rawStageExpr + `)
				order by n.completed_at desc nulls last, coalesce(phase.phase_order, -1) desc, n.sort_order desc, n.id desc
			) as stage_completion_rank
		from requirement_nodes n
		join valid_delivery_requirements r on r.id = n.requirement_id
		left join requirement_phases phase on phase.id = n.requirement_phase_id and phase.deleted_at is null
		where n.deleted_at is null
	), ordered_nodes as (
		select ordered_node.*,
			` + previousCompletionExpr + ` as previous_completed_at
		from ordered_nodes_with_adjacent ordered_node
		left join stage_completion on stage_completion.requirement_id = ordered_node.requirement_id
	), node_intervals as (
		select ordered_node.requirement_id, ` + stageExpr + ` as node_code,
			ordered_node.previous_completed_at,
			ordered_node.started_at,
			ordered_node.completed_at,
			extract(epoch from (ordered_node.completed_at - ordered_node.previous_completed_at)) as dwell_seconds,
			case when ordered_node.started_at is null then 0
				when ordered_node.started_at >= ordered_node.completed_at then 0
				when ordered_node.started_at <= ordered_node.previous_completed_at then extract(epoch from (ordered_node.completed_at - ordered_node.previous_completed_at))
				else extract(epoch from (ordered_node.completed_at - ordered_node.started_at)) end as execution_seconds
		from ordered_nodes ordered_node
		where ordered_node.status = 'done'
			and ordered_node.previous_completed_at is not null and ordered_node.completed_at is not null
			and ordered_node.completed_at > ordered_node.previous_completed_at
			and (` + stageExpr + `) is not null
			and ((` + stageExpr + `) not in ('development', 'testing') or ordered_node.stage_completion_rank = 1)
	), requirement_stage_samples as (
		select requirement_id, node_code, sum(dwell_seconds) as dwell_seconds,
			sum(execution_seconds) as execution_seconds,
			sum(dwell_seconds - execution_seconds) as waiting_seconds,
			min(previous_completed_at) as previous_node_completed_at,
			min(started_at) as node_started_at,
			max(completed_at) as node_completed_at
		from node_intervals group by requirement_id, node_code
	), node_stage_diagnostics as (
		select ordered_node.requirement_id, ` + stageExpr + ` as node_code,
			bool_or(ordered_node.status = 'done' and ordered_node.completed_at is not null) as has_completed,
			bool_or(ordered_node.previous_completed_at is not null) as has_previous_completion,
			bool_or(ordered_node.previous_completed_at is not null and ordered_node.completed_at > ordered_node.previous_completed_at) as has_valid_time
		from ordered_nodes ordered_node
		where (` + stageExpr + `) is not null
		group by ordered_node.requirement_id, (` + stageExpr + `)
	), candidate_requirements as (select * from valid_delivery_requirements)`

	includeCondition := "requirement_stage_sample.requirement_id is not null"
	reasonCase := `case
			when node_stage_diagnostic.requirement_id is null then 'node_not_created'
			when not node_stage_diagnostic.has_completed then 'node_not_completed'
			when not node_stage_diagnostic.has_previous_completion then 'previous_node_completion_missing'
			when not node_stage_diagnostic.has_valid_time then 'node_time_invalid'
			when requirement_stage_sample.requirement_id is null then 'node_missing_or_incomplete'
			else '' end`
	if excludeOutliers {
		includeCondition += nodeDwellSampleBoundsJoinWhere("requirement_stage_sample", true, rules...)
		reasonCase = fmt.Sprintf(`case
			when node_stage_diagnostic.requirement_id is null then 'node_not_created'
			when not node_stage_diagnostic.has_completed then 'node_not_completed'
			when not node_stage_diagnostic.has_previous_completion then 'previous_node_completion_missing'
			when not node_stage_diagnostic.has_valid_time then 'node_time_invalid'
			when requirement_stage_sample.requirement_id is null then 'node_missing_or_incomplete'
			when requirement_stage_sample.dwell_seconds < %s then 'node_dwell_too_short'
			when requirement_stage_sample.waiting_seconds > %s then 'node_wait_too_long'
			else '' end`, strconv.Itoa(nodeDwellMinSeconds), formatOutlierNumber(limits.stageWaitSeconds()))
	}

	if mode == "legacy" {
		stageExpr = metricsNodeStageCase("n")
		outlierCondition := ""
		if excludeOutliers {
			outlierCondition = " and " + deliveryCycleBoundsCondition(rules...)
		}
		cte = `with scoped_requirements as (
			select r.* from requirements r where ` + where + `
		), node_span as (
			select n.requirement_id, ` + deliveryCycleNodeStarts + `
			from requirement_nodes n join scoped_requirements sr on sr.id = n.requirement_id
			where n.deleted_at is null group by n.requirement_id
		), node_intervals as (
			select n.requirement_id, ` + stageExpr + ` as node_code,
				n.started_at,
				n.completed_at,
				extract(epoch from (n.completed_at - n.started_at)) as dwell_seconds
			from requirement_nodes n
			join scoped_requirements r on r.id = n.requirement_id
			left join node_span on node_span.requirement_id = r.id
			where n.deleted_at is null and n.status = 'done'
				and n.started_at is not null and n.completed_at is not null and n.completed_at > n.started_at
				and (` + stageExpr + `) is not null` + outlierCondition + `
		), requirement_stage_samples as (
			select requirement_id, node_code, sum(dwell_seconds) as dwell_seconds,
				sum(dwell_seconds) as execution_seconds, 0::numeric as waiting_seconds,
				null::timestamptz as previous_node_completed_at,
				min(started_at) as node_started_at,
				max(completed_at) as node_completed_at
			from node_intervals group by requirement_id, node_code
		), node_stage_diagnostics as (
			select n.requirement_id, ` + stageExpr + ` as node_code,
				bool_or(n.status = 'done' and n.completed_at is not null) as has_completed,
				bool_or(n.started_at is not null) as has_started,
				bool_or(n.started_at is not null and n.completed_at is not null and n.completed_at > n.started_at) as has_valid_time
			from requirement_nodes n join scoped_requirements r on r.id = n.requirement_id
			where n.deleted_at is null and (` + stageExpr + `) is not null
			group by n.requirement_id, (` + stageExpr + `)
		), candidate_requirements as (select * from scoped_requirements)`
		includeCondition = "requirement_stage_sample.requirement_id is not null"
		legacyMissingReason := "node_missing_or_incomplete"
		if excludeOutliers {
			legacyMissingReason = "delivery_cycle_out_of_range"
		}
		reasonCase = `case
			when node_stage_diagnostic.requirement_id is null then 'node_not_created'
			when not node_stage_diagnostic.has_completed then 'node_not_completed'
			when not node_stage_diagnostic.has_started then 'node_start_missing'
			when not node_stage_diagnostic.has_valid_time then 'node_time_invalid'
			when requirement_stage_sample.requirement_id is null then '` + legacyMissingReason + `'
			else '' end`
	}

	return cte + `, classified as (
		select r.id::text as requirement_id, r.requirement_no, r.title,
			coalesce(p.name, '') as project_name, coalesce(b.name, '') as business_name,
			r.status, r.created_at, r.completed_at,
			requirement_stage_sample.dwell_seconds,
			requirement_stage_sample.execution_seconds,
			requirement_stage_sample.waiting_seconds,
			requirement_stage_sample.previous_node_completed_at,
			requirement_stage_sample.node_started_at,
			requirement_stage_sample.node_completed_at,
			(` + includeCondition + `) as included,
			` + reasonCase + ` as reason_code
		from candidate_requirements r
		left join requirement_stage_samples requirement_stage_sample
			on requirement_stage_sample.requirement_id = r.id
			and requirement_stage_sample.node_code = ` + nodePlaceholder + `
		left join node_stage_diagnostics node_stage_diagnostic
			on node_stage_diagnostic.requirement_id = r.id
			and node_stage_diagnostic.node_code = ` + nodePlaceholder + `
		left join projects p on p.id = r.project_id
		left join business b on b.id = coalesce(r.lead_business_id, p.lead_business_id) and b.deleted_at is null
	), filtered as (
		select * from classified ` + scopeWhere + `
	)
	select filtered.*, count(*) over() as total_count
	from filtered
	order by included desc, dwell_seconds desc nulls last, created_at desc
	limit ` + strconv.Itoa(page.Limit) + ` offset ` + strconv.Itoa(page.Offset)
}

func nodeDwellRowsToDTO(rows []nodeDwellAggregateRow) []nodeDwellDTO {
	byCode := make(map[string]nodeDwellDTO, len(rows))
	for _, row := range rows {
		byCode[row.NodeCode] = nodeDwellDTO{
			NodeCode:            row.NodeCode,
			ScopeCount:          row.ScopeCount,
			Count:               row.Count,
			ExcludedCount:       row.ExcludedCount,
			AvgSeconds:          round2(row.Avg),
			AvgHours:            round2(row.Avg / 3600),
			AvgExecutionSeconds: round2(row.AvgExecution),
			AvgExecutionHours:   round2(row.AvgExecution / 3600),
			AvgWaitingSeconds:   round2(row.AvgWaiting),
			AvgWaitingHours:     round2(row.AvgWaiting / 3600),
			P50Seconds:          round2(row.P50),
			P50Hours:            round2(row.P50 / 3600),
			P90Seconds:          round2(row.P90),
			P90Hours:            round2(row.P90 / 3600),
		}
	}

	result := make([]nodeDwellDTO, 0, len(rows))
	for _, stage := range nodeDwellStages {
		if dto, ok := byCode[stage.Code]; ok {
			dto.Title = stage.Label
			result = append(result, dto)
		}
	}
	return result
}

func scopedRequirementsWhere(where, requirementStatus string) string {
	if normalizeRequirementStatusScope(requirementStatus) == "all" {
		return where
	}
	return where + ` and r.status = 'DONE' and r.completed_at is not null`
}

func normalizeRequirementStatusScope(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "all":
		return "all"
	default:
		return "completed"
	}
}

func deliveryCycleSegmentsQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	outlierCondition := deliveryCycleOutlierWhere(excludeOutliers, rules...)
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, task_plan as (
		select
			wi.requirement_id,
			min(wi.planned_start_at) as planned_start_at,
			max(wi.planned_end_at) as planned_end_at,
			count(distinct coalesce(wi.assignee_user_id::text, wi.id::text) || ':' || scheduled_day.work_day::text)::numeric as total_scheduled_days
		from work_items wi
		join scoped_requirements sr on sr.id::text = wi.requirement_id::text
		cross join lateral generate_series(wi.planned_start_at::date, wi.planned_end_at::date, interval '1 day') as scheduled_day(work_day)
		where wi.deleted_at is null
			and wi.planned_start_at is not null
			and wi.planned_end_at is not null
			and wi.planned_end_at::date >= wi.planned_start_at::date
		group by wi.requirement_id
	), base as (
		select
			case
				when coalesce(task_plan.total_scheduled_days, 0) >= 10
				or coalesce(business_scope.business_count, 0) >= 2 then 'complex'
				else 'simple'
			end as segment,
			` + deliveryCycleSecondsExpr + ` as cycle_seconds
		from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		left join task_plan on task_plan.requirement_id = r.id::text
		left join lateral (
			select count(distinct business_id) as business_count
			from (
				select r.business_id
				where r.business_id is not null
				union
				select rb.business_id
				from requirement_business rb
				where rb.requirement_id = r.id
					and rb.business_id is not null
			) biz
		) business_scope on true
			where true` + outlierCondition + `
	)
	select
		segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	group by segment
	order by case segment when 'complex' then 1 else 2 end`
}

func deliveryCycleRoleSegmentsQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	outlierCondition := deliveryCycleOutlierWhere(excludeOutliers, rules...)
	developmentRoleKeyList := sqlStringList(developmentRoleKeys)
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, work_item_assignees as (
		select distinct
			wi.requirement_id::text as requirement_id,
			wi.assignee_user_id
		from work_items wi
		join scoped_requirements sr on sr.id::text = wi.requirement_id::text
		join requirement_nodes rn on rn.id::text = wi.requirement_node_id::text
			and rn.requirement_id::text = wi.requirement_id::text
			and rn.deleted_at is null
		where wi.deleted_at is null
			and wi.assignee_user_id is not null
	), role_scope as (
		select
			wia.requirement_id,
			count(distinct upper(ro.role_key)) filter (where upper(ro.role_key) in (` + developmentRoleKeyList + `)) as role_count
		from work_item_assignees wia
		join user_roles ur on ur.user_id::text = wia.assignee_user_id::text and ur.deleted_at is null
		join roles ro on ro.id = ur.role_id and ro.deleted_at is null and ro.status = 'ACTIVE'
		group by wia.requirement_id
	), base as (
		select
			case
				when coalesce(role_scope.role_count, 0) >= 2 then 'multi_dev_role'
				else 'single_dev_role'
			end as segment,
			` + deliveryCycleSecondsExpr + ` as cycle_seconds
		from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		left join role_scope on role_scope.requirement_id = r.id::text
		where true` + outlierCondition + `
	)
	select
		segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	group by segment
	order by case segment when 'single_dev_role' then 1 when 'multi_dev_role' then 2 else 9 end`
}

func deliveryCyclePrioritySegmentsQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	outlierCondition := deliveryCycleOutlierWhere(excludeOutliers, rules...)
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, base as (
		select
			coalesce(nullif(upper(trim(r.priority)), ''), '未设置') as segment,
			` + deliveryCycleSecondsExpr + ` as cycle_seconds
		from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		where true` + outlierCondition + `
	)
	select
		segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	group by segment
	order by case segment
		when 'P0' then 0
		when 'P1' then 1
		when 'P2' then 2
		when 'P3' then 3
		when 'P4' then 4
		else 99
	end, segment`
}

const deliveryComplexityExpr = `case when upper(trim(r.info_review_complexity)) in ('L1', 'L2', 'L3', 'L4')
    then upper(trim(r.info_review_complexity)) else 'complexity_other' end`

func deliveryCycleComplexitySegmentsQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	outlierCondition := deliveryCycleOutlierWhere(excludeOutliers, rules...)
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, base as (
		select
			` + deliveryComplexityExpr + ` as segment,
			` + deliveryCycleSecondsExpr + ` as cycle_seconds
		from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		where true` + outlierCondition + `
	)
	select
		segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	group by segment
	order by case segment
		when 'L1' then 1
		when 'L2' then 2
		when 'L3' then 3
		when 'L4' then 4
		else 9
	end`
}

func deliveryCycleFormSegmentsQuery(where string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	outlierCondition := deliveryCycleOutlierWhere(excludeOutliers, rules...)
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, base as (
		select
			` + deliveryFormExpr + ` as segment,
			` + deliveryCycleSecondsExpr + ` as cycle_seconds
		from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		where true` + outlierCondition + `
	)
	select
		segment,
		count(*) as cnt,
		coalesce(avg(cycle_seconds), 0) as avg_seconds,
		coalesce(percentile_cont(0.5) within group (order by cycle_seconds), 0) as p50_seconds,
		coalesce(percentile_cont(0.8) within group (order by cycle_seconds), 0) as p80_seconds,
		coalesce(percentile_cont(0.9) within group (order by cycle_seconds), 0) as p90_seconds
	from base
	group by segment
	order by segment`
}

func deliveryCycleDetailsQuery(where, segment string, startIndex int, excludeOutliers bool, page metricsPage, rules ...deliveryOutlierRules) string {
	segmentFilter := ""
	if segment != "" {
		segmentFilter = "where segment = " + pgPlaceholder(startIndex)
	}
	outlierCondition := deliveryCycleOutlierWhere(excludeOutliers, rules...)
	developmentRoleKeyList := sqlStringList(developmentRoleKeys)
	segmentExpr := `case
				when coalesce(task_plan.total_scheduled_days, 0) >= 10
				or coalesce(business_scope.business_count, 0) >= 2 then 'complex'
				else 'simple'
			end`
	if segment == "product" || segment == "quick_opt" {
		segmentExpr = deliveryFormExpr
	} else if segment == "P0" || segment == "P1" || segment == "P2" || segment == "P3" || segment == "P4" || segment == "未设置" {
		segmentExpr = `coalesce(nullif(upper(trim(r.priority)), ''), '未设置')`
	} else if segment == "L1" || segment == "L2" || segment == "L3" || segment == "L4" || segment == "complexity_other" {
		segmentExpr = deliveryComplexityExpr
	} else if segment == "single_dev_role" || segment == "multi_dev_role" {
		segmentExpr = `case
				when coalesce(role_scope.role_count, 0) >= 2 then 'multi_dev_role'
				else 'single_dev_role'
			end`
	}
	// Expensive display-only task/role summaries are needed for the requested page only.
	detailScope := "scoped_requirements"
	pageCTE := ""
	totalProjection := ", count(*) over() as total_count"
	baseTotal := ""
	pageClause := "limit " + strconv.Itoa(page.Limit) + " offset " + strconv.Itoa(page.Offset)
	if segment == "" {
		detailScope = "paged_requirements"
		pageCTE = `, paged_requirements as materialized (
			select r.*, count(*) over() as total_count
			from scoped_requirements r
			left join node_span on node_span.requirement_id = r.id
			where true` + outlierCondition + `
			order by ` + deliveryCycleSecondsExpr + ` desc, r.id
			` + pageClause + `
		)`
		baseTotal = "r.total_count,"
		totalProjection = ""
		pageClause = ""
		outlierCondition = ""
	}

	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(where) + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + pageCTE + `, task_plan as (
		select
			wi.requirement_id,
			min(wi.planned_start_at) as planned_start_at,
			max(wi.planned_end_at) as planned_end_at,
			count(distinct coalesce(wi.assignee_user_id::text, wi.id::text) || ':' || scheduled_day.work_day::text)::numeric as total_scheduled_days
		from work_items wi
		join ` + detailScope + ` sr on sr.id::text = wi.requirement_id::text
		cross join lateral generate_series(wi.planned_start_at::date, wi.planned_end_at::date, interval '1 day') as scheduled_day(work_day)
		where wi.deleted_at is null
			and wi.planned_start_at is not null
			and wi.planned_end_at is not null
			and wi.planned_end_at::date >= wi.planned_start_at::date
		group by wi.requirement_id
	), work_item_assignees as (
		select distinct
			wi.requirement_id::text as requirement_id,
			wi.assignee_user_id
		from work_items wi
		join ` + detailScope + ` sr on sr.id::text = wi.requirement_id::text
		join requirement_nodes rn on rn.id::text = wi.requirement_node_id::text
			and rn.requirement_id::text = wi.requirement_id::text
			and rn.deleted_at is null
		where wi.deleted_at is null
			and wi.assignee_user_id is not null
	), role_scope as (
		select
			wia.requirement_id,
			count(distinct upper(ro.role_key)) filter (where upper(ro.role_key) in (` + developmentRoleKeyList + `)) as role_count,
			string_agg(distinct upper(ro.role_key), ',' order by upper(ro.role_key)) filter (where upper(ro.role_key) in (` + developmentRoleKeyList + `)) as role_keys
		from work_item_assignees wia
		join user_roles ur on ur.user_id::text = wia.assignee_user_id::text and ur.deleted_at is null
		join roles ro on ro.id = ur.role_id and ro.deleted_at is null and ro.status = 'ACTIVE'
		group by wia.requirement_id
	), base as (
		select
			` + baseTotal + `
			r.id::text as requirement_id,
			r.requirement_no,
			r.title,
			coalesce(p.name, '') as project_name,
			coalesce(b.name, '') as business_name,
			coalesce(to_char(task_plan.planned_start_at, 'YYYY-MM-DD') || ' ~ ' || to_char(task_plan.planned_end_at, 'YYYY-MM-DD'), '') as iteration,
			coalesce(task_plan.total_scheduled_days, 0) as all_work_days,
			coalesce(role_scope.role_count, 0) as development_role_count,
			coalesce(role_scope.role_keys, '') as development_roles,
			` + segmentExpr + ` as segment,
			` + deliveryCycleSecondsExpr + ` as delivery_seconds,
			` + deliveryCycleSecondsExpr + ` / 86400.0 as delivery_days,
            ` + deliveryCycleStartExpr + ` as delivery_started_at,
			r.created_at,
			r.completed_at as completed_at
		from ` + detailScope + ` r
		left join node_span on node_span.requirement_id = r.id
		left join task_plan on task_plan.requirement_id = r.id::text
		left join role_scope on role_scope.requirement_id = r.id::text
		left join lateral (
			select count(distinct business_id) as business_count
			from (
				select r.business_id
				where r.business_id is not null
				union
				select rb.business_id
				from requirement_business rb
				where rb.requirement_id = r.id
					and rb.business_id is not null
			) biz
		) business_scope on true
		left join projects p on p.id = r.project_id
		left join business b on b.id = coalesce(r.lead_business_id, p.lead_business_id)
			and b.deleted_at is null
		where true` + outlierCondition + `
	)
	select base.*` + totalProjection + `
	from base
	` + segmentFilter + `
	order by delivery_seconds desc, requirement_id
	` + pageClause
}

func deliveryCycleExclusionsQuery(where string, excludeOutliers bool, page metricsPage, rules ...deliveryOutlierRules) string {
	limits := effectiveDeliveryOutlierRules(rules...)
	deliverySecondsExpr := deliveryCycleSecondsExpr
	outlierReasons := ""
	stageWaitReason := ""
	if excludeOutliers {
		stageWaitReason = `
				when exists (
					select 1
					from abnormal_delivery_stage_waits abnormal_wait
					where abnormal_wait.requirement_id = r.id
				) then 'stage_wait_too_long'`
		outlierReasons = `
				when ` + deliverySecondsExpr + ` < ` + formatOutlierNumber(limits.minSeconds()) + ` then 'delivery_cycle_too_short'
				when ` + deliverySecondsExpr + ` > ` + formatOutlierNumber(limits.maxSeconds()) + ` then 'delivery_cycle_too_long'`
	}
	return `with scoped_requirements as (
		select r.*
		from requirements r
		where ` + where + `
	), node_span as (
		select
			n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join scoped_requirements sr on sr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("scoped_requirements", excludeOutliers, rules...) + `, task_plan as (
		select
			wi.requirement_id,
			min(wi.planned_start_at) as planned_start_at,
			max(wi.planned_end_at) as planned_end_at,
			count(distinct coalesce(wi.assignee_user_id::text, wi.id::text) || ':' || scheduled_day.work_day::text)::numeric as total_scheduled_days
		from work_items wi
		join scoped_requirements sr on sr.id::text = wi.requirement_id::text
		cross join lateral generate_series(wi.planned_start_at::date, wi.planned_end_at::date, interval '1 day') as scheduled_day(work_day)
		where wi.deleted_at is null
			and wi.planned_start_at is not null
			and wi.planned_end_at is not null
			and wi.planned_end_at::date >= wi.planned_start_at::date
		group by wi.requirement_id
	), base as (
		select
			r.id::text as requirement_id,
			r.requirement_no,
			r.title,
			coalesce(p.name, '') as project_name,
			coalesce(b.name, '') as business_name,
			coalesce(to_char(task_plan.planned_start_at, 'YYYY-MM-DD') || ' ~ ' || to_char(task_plan.planned_end_at, 'YYYY-MM-DD'), '') as iteration,
			coalesce(task_plan.total_scheduled_days, 0) as all_work_days,
			case
				when coalesce(task_plan.total_scheduled_days, 0) >= 10
				or coalesce(business_scope.business_count, 0) >= 2 then 'complex'
				else 'simple'
			end as segment,
			` + deliverySecondsExpr + ` as delivery_seconds,
			case
				when r.status = 'DONE' and r.completed_at is not null then ` + deliverySecondsExpr + ` / 86400.0
				else null
			end as delivery_days,
            ` + deliveryCycleStartExpr + ` as delivery_started_at,
			r.created_at,
			case
				when r.status = 'DONE' and r.completed_at is not null then r.completed_at
				else null
			end as completed_at,
			case
				when r.status <> 'DONE' or r.completed_at is null then 'requirement_not_completed'
                when ` + deliveryCycleStartExpr + ` is null then 'delivery_start_missing'
                when ` + deliveryCycleSecondsExpr + ` < 0 then 'negative_delivery_cycle'` + stageWaitReason + outlierReasons + `
				else ''
			end as reason_code
		from scoped_requirements r
		left join node_span on node_span.requirement_id = r.id
		left join task_plan on task_plan.requirement_id = r.id::text
		left join lateral (
			select count(distinct business_id) as business_count
			from (
				select r.business_id
				where r.business_id is not null
				union
				select rb.business_id
				from requirement_business rb
				where rb.requirement_id = r.id
					and rb.business_id is not null
			) biz
		) business_scope on true
		left join projects p on p.id = r.project_id
		left join business b on b.id = coalesce(r.lead_business_id, p.lead_business_id)
			and b.deleted_at is null
	)
	select base.*, count(*) over() as total_count
	from base
	where reason_code <> ''
	order by case reason_code
		when 'requirement_not_completed' then 1
		when 'stage_wait_too_long' then 2
		when 'delivery_cycle_too_short' then 3
		when 'delivery_cycle_too_long' then 4
		else 9
	end, coalesce(delivery_seconds, 0) desc, created_at desc
	limit ` + strconv.Itoa(page.Limit) + ` offset ` + strconv.Itoa(page.Offset)
}

func deliveryCycleExclusionReasonText(code string, rules ...deliveryOutlierRules) string {
	limits := effectiveDeliveryOutlierRules(rules...)
	switch strings.TrimSpace(code) {
	case "requirement_not_completed":
		return "需求未完成或缺少需求完成时间"
	case "delivery_start_missing":
		return "缺少需求设计或需求开发节点开始时间"
	case "negative_delivery_cycle":
		return "需求完成时间早于交付起点"
	case "delivery_cycle_too_short":
		return fmt.Sprintf("交付周期小于 %g 天，被异常样本规则排除", limits.MinDays)
	case "delivery_cycle_too_long":
		return fmt.Sprintf("交付周期大于 %g 天，被异常样本规则排除", limits.MaxDays)
	case "stage_wait_too_long":
		return fmt.Sprintf("任一核心阶段等待超过 %g 天，被异常样本规则排除", limits.StageWaitDays)
	default:
		return "不满足当前交付周期计算口径"
	}
}

func deliveryCycleOutlierWhere(excludeOutliers bool, rules ...deliveryOutlierRules) string {
	if !excludeOutliers {
		return ` and ` + deliveryCycleValidCondition
	}
	return ` and ` + deliveryCycleValidCondition + `
					and ` + deliveryCycleBoundsCondition(rules...) + deliveryStageWaitExclusionWhere("r", true)
}

type businessDeliveryAggRow struct {
	Level            string   `gorm:"column:level"`
	BusinessID       string   `gorm:"column:business_id"`
	BusinessName     string   `gorm:"column:business_name"`
	ParentBusinessID string   `gorm:"column:parent_business_id"`
	Total            int64    `gorm:"column:total"`
	Completed        int64    `gorm:"column:completed"`
	SampleCount      int64    `gorm:"column:sample_count"`
	ExcludedCount    int64    `gorm:"column:excluded_count"`
	AvgSeconds       *float64 `gorm:"column:avg_seconds"`
}

func businessDeliveryRequirementIssueText(code string) string {
	switch code {
	case "done_without_completed_at":
		return "状态为已完成，但缺少完成时间"
	case "completed_at_without_done":
		return "存在完成时间，但需求状态不是已完成"
	case "negative_delivery_cycle":
		return "需求完成时间早于交付起点"
	case "delivery_start_missing":
		return "缺少需求设计或需求开发节点开始时间"
	default:
		return ""
	}
}

func businessDeliveryRequirementDetailsQuery(baseWhere, businessPlaceholder, scope string, page metricsPage) string {
	scopeCondition := ""
	if scope == "completed" {
		scopeCondition = " and r.status = 'DONE' and r.completed_at is not null"
	}
	reasonCode := `case
			when r.status = 'DONE' and r.completed_at is null then 'done_without_completed_at'
			when r.status <> 'DONE' and r.completed_at is not null then 'completed_at_without_done'
			when r.status = 'DONE' and ` + deliveryCycleStartExpr + ` is null then 'delivery_start_missing'
            when r.completed_at < ` + deliveryCycleStartExpr + ` then 'negative_delivery_cycle'
			else ''
		end`
	return `with base_requirements as (
		select r.*
		from requirements r
		where ` + baseWhere + `
	), business_owner as (
		select br.id as requirement_id, b.id as business_id, b.name as business_name,
			parent_b.id as parent_business_id, parent_b.name as parent_business_name
		from base_requirements br
		left join projects owner_project on owner_project.id = br.project_id
		left join business b on b.id = coalesce(br.lead_business_id, owner_project.lead_business_id)
			and b.deleted_at is null
		left join business parent_b on parent_b.id = b.parent_id and parent_b.deleted_at is null
	), business_scope as (
		select distinct requirement_id,
			coalesce(parent_business_id, business_id)::text as business_id,
			coalesce(parent_business_name, business_name) as business_name
		from business_owner
		where business_id is not null
		union
		select distinct requirement_id, business_id::text, business_name
		from business_owner
		where parent_business_id is not null
		union
		select requirement_id, '` + metricsUnassignedBusinessID + `' as business_id, '未归属' as business_name
		from business_owner
		where business_id is null
	), selected_requirements as (
		select r.*, selected_business.business_name as selected_business_name
		from base_requirements r
		join business_scope selected_business on selected_business.requirement_id = r.id
		where selected_business.business_id = ` + businessPlaceholder + scopeCondition + `
	), node_span as (
		select n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join selected_requirements r on r.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	), details as (
		select
			r.id::text as requirement_id,
			r.requirement_no,
			r.title,
			coalesce(p.name, '') as project_name,
			r.selected_business_name as business_name,
			r.status,
			case when r.status = 'DONE' and r.completed_at is not null
				then ` + deliveryCycleSecondsExpr + ` / 86400.0
			end as delivery_days,
			r.created_at,
			r.completed_at,
			` + reasonCode + ` as reason_code,
			case when (` + reasonCode + `) <> '' then 1 else 0 end as has_data_issue
		from selected_requirements r
		left join node_span on node_span.requirement_id = r.id
		left join projects p on p.id = r.project_id and p.deleted_at is null
	)
	select details.*, count(*) over() as total_count
	from details
	order by has_data_issue desc, delivery_days desc nulls last, created_at desc
	limit ` + strconv.Itoa(page.Limit) + ` offset ` + strconv.Itoa(page.Offset)
}

func businessDeliveryAggregateQuery(baseWhere, timeWhere, businessRowCondition string, excludeOutliers bool, rules ...deliveryOutlierRules) string {
	limits := effectiveDeliveryOutlierRules(rules...)
	sampleCondition := "dr.cycle_seconds is not null and dr.cycle_seconds >= 0"
	exclusionCondition := "dr.id is not null and (dr.cycle_seconds is null or dr.cycle_seconds < 0)"
	if excludeOutliers {
		sampleCondition = fmt.Sprintf(`dr.cycle_seconds between %s and %s
			and not exists (
				select 1 from abnormal_delivery_stage_waits abnormal_wait
				where abnormal_wait.requirement_id = dr.id
			)`, formatOutlierNumber(limits.minSeconds()), formatOutlierNumber(limits.maxSeconds()))
		exclusionCondition = fmt.Sprintf(`dr.cycle_seconds is null or dr.cycle_seconds < %s or dr.cycle_seconds > %s
			or exists (
				select 1 from abnormal_delivery_stage_waits abnormal_wait
				where abnormal_wait.requirement_id = dr.id
			)`, formatOutlierNumber(limits.minSeconds()), formatOutlierNumber(limits.maxSeconds()))
	}
	return `with base_requirements as (
		select r.*
		from requirements r
		where ` + baseWhere + `
	), delivery_requirements as (
		select r.*
		from requirements r
		where ` + completedRequirementsWhere(timeWhere) + `
	), business_owner as (
		select br.id as requirement_id, b.id as business_id, b.name as business_name,
			parent_b.id as parent_business_id, parent_b.name as parent_business_name
		from base_requirements br
		left join projects owner_project on owner_project.id = br.project_id
		left join business b on b.id = coalesce(br.lead_business_id, owner_project.lead_business_id)
			and b.deleted_at is null
		left join business parent_b on parent_b.id = b.parent_id and parent_b.deleted_at is null
	), business_scope as (
		select distinct requirement_id, 'parent' as level,
			coalesce(parent_business_id, business_id)::text as business_id,
			coalesce(parent_business_name, business_name) as business_name,
			'' as parent_business_id
		from business_owner
		where business_id is not null
		union
		select distinct requirement_id, 'child' as level,
			business_id::text as business_id, business_name,
			parent_business_id::text as parent_business_id
		from business_owner
		where parent_business_id is not null
		union
		select requirement_id, 'parent' as level,
			'` + metricsUnassignedBusinessID + `' as business_id, '未归属' as business_name,
			'' as parent_business_id
		from business_owner
		where business_id is null
		union
		select null::uuid as requirement_id, 'parent' as level,
			root_business.id::text as business_id, root_business.name as business_name,
			'' as parent_business_id
		from business root_business
		where root_business.deleted_at is null and root_business.parent_id is null
		union
		select null::uuid as requirement_id, 'parent' as level,
			'` + metricsUnassignedBusinessID + `' as business_id, '未归属' as business_name,
			'' as parent_business_id
	), node_span as (
		select n.requirement_id,
			` + deliveryCycleNodeStarts + `
		from requirement_nodes n
		join delivery_requirements dr on dr.id = n.requirement_id
		where n.deleted_at is null
		group by n.requirement_id
	)` + deliveryStageWaitCTEs("delivery_requirements", excludeOutliers, rules...) + `, delivery_rows as (
		select dr.id,
			` + strings.ReplaceAll(deliveryCycleSecondsExpr, "r.", "dr.") + ` as cycle_seconds
		from delivery_requirements dr
		left join node_span on node_span.requirement_id = dr.id
	)
	select
		bs.level,
		bs.business_id,
		bs.business_name,
		bs.parent_business_id,
		count(distinct br.id) as total,
		count(distinct br.id) filter (where br.status = 'DONE' and br.completed_at is not null) as completed,
		count(distinct dr.id) filter (where ` + sampleCondition + `) as sample_count,
		count(distinct dr.id) filter (where ` + exclusionCondition + `) as excluded_count,
		avg(dr.cycle_seconds) filter (where ` + sampleCondition + `) as avg_seconds
		from business_scope bs
		left join base_requirements br on br.id = bs.requirement_id
		left join delivery_rows dr on dr.id = br.id
		where (` + businessRowCondition + `) and ` + metricsBusinessAllowedSQL("bs.business_id") + `
		and (bs.business_id = '` + metricsUnassignedBusinessID + `' or exists (
			select 1 from business visible_business
			left join business visible_parent on visible_parent.id = visible_business.parent_id
			where visible_business.id::text = bs.business_id
				and visible_business.status = 'ACTIVE' and visible_business.deleted_at is null
				and (visible_business.parent_id is null
					or (visible_parent.status = 'ACTIVE' and visible_parent.deleted_at is null))
		))
		group by bs.level, bs.business_id, bs.business_name, bs.parent_business_id`
}

func mergeBusinessDeliveryAggregateRows(rows []businessDeliveryAggRow) []businessDeliveryRowDTO {
	return mergeBusinessDeliveryRows(rows, rows, rows)
}

func mergeBusinessDeliveryRows(baseRows, deliveryRows, excludedRows []businessDeliveryAggRow) []businessDeliveryRowDTO {
	byKey := make(map[string]*businessDeliveryRowDTO, len(baseRows)+len(deliveryRows))
	order := make([]string, 0, len(baseRows))
	upsert := func(row businessDeliveryAggRow) *businessDeliveryRowDTO {
		key := row.Level + ":" + row.BusinessID
		if existing := byKey[key]; existing != nil {
			return existing
		}
		dto := &businessDeliveryRowDTO{
			BusinessID:       row.BusinessID,
			BusinessName:     row.BusinessName,
			Level:            row.Level,
			ParentBusinessID: row.ParentBusinessID,
			Children:         []businessDeliveryRowDTO{},
		}
		byKey[key] = dto
		order = append(order, key)
		return dto
	}
	for _, row := range baseRows {
		dto := upsert(row)
		dto.Total = row.Total
		dto.Completed = row.Completed
	}
	for _, row := range deliveryRows {
		dto := upsert(row)
		dto.SampleCount = row.SampleCount
		if row.AvgSeconds != nil {
			avgDays := round2(*row.AvgSeconds / 86400)
			avgHours := round2(*row.AvgSeconds / 3600)
			dto.AvgDeliveryDays = &avgDays
			dto.AvgDeliveryHours = &avgHours
		}
	}
	for _, row := range excludedRows {
		dto := upsert(row)
		dto.ExcludedCount = row.ExcludedCount
	}

	var roots []businessDeliveryRowDTO
	childKeysByParent := map[string][]string{}
	for _, key := range order {
		row := byKey[key]
		if row == nil {
			continue
		}
		if row.Level == "child" && row.ParentBusinessID != "" {
			childKeysByParent[row.ParentBusinessID] = append(childKeysByParent[row.ParentBusinessID], key)
		}
	}
	for _, key := range order {
		row := byKey[key]
		if row == nil || row.Level != "parent" {
			continue
		}
		for _, childKey := range childKeysByParent[row.BusinessID] {
			child := byKey[childKey]
			if child == nil {
				continue
			}
			row.Children = append(row.Children, *child)
		}
		if len(row.Children) == 0 {
			row.Children = nil
		}
		roots = append(roots, *row)
	}
	return roots
}

func normalizeDeliveryCycleSegment(segment string) string {
	switch strings.ToLower(strings.TrimSpace(segment)) {
	case "product", "quick_opt", "complexity_other":
		return strings.ToLower(strings.TrimSpace(segment))
	case "p0":
		return "P0"
	case "p1":
		return "P1"
	case "p2":
		return "P2"
	case "p3":
		return "P3"
	case "p4":
		return "P4"
	case "未设置":
		return "未设置"
	case "l1":
		return "L1"
	case "l2":
		return "L2"
	case "l3":
		return "L3"
	case "l4":
		return "L4"
	case "complex":
		return "complex"
	case "simple":
		return "simple"
	case "single_dev_role":
		return "single_dev_role"
	case "multi_dev_role":
		return "multi_dev_role"
	default:
		return ""
	}
}

func displayDeliveryCycleSegment(segment string) string {
	normalized := normalizeDeliveryCycleSegment(segment)
	switch normalized {
	case "product":
		return "产品需求"
	case "quick_opt":
		return "快速优化"
	case "complexity_other":
		return "其他"
	case "P0", "P1", "P2", "P3", "P4", "未设置", "L1", "L2", "L3", "L4":
		return normalized
	case "complex":
		return "复杂需求"
	case "simple":
		return "简单需求"
	case "single_dev_role":
		return "单一研发角色"
	case "multi_dev_role":
		return "多研发角色"
	default:
		return "总体"
	}
}

// ───────────────────────── 数值工具 ─────────────────────────

func pgPlaceholder(index int) string {
	return fmt.Sprintf("$%d", index)
}

func pgPlaceholders(startIndex, count int) []string {
	placeholders := make([]string, count)
	for i := 0; i < count; i++ {
		placeholders[i] = pgPlaceholder(startIndex + i)
	}
	return placeholders
}

func sqlStringList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, "'"+strings.ReplaceAll(value, "'", "''")+"'")
	}
	return strings.Join(quoted, ",")
}

func round2(v float64) float64 {
	return float64(int64(v*100+sign(v)*0.5)) / 100
}

func float64Ptr(v float64) *float64 {
	return &v
}

func rate(num, den int64) float64 {
	if den <= 0 {
		return 0
	}
	return float64(int64(float64(num)/float64(den)*10000+0.5)) / 10000
}

func metricsOtherTaskCount(total int64, known ...int64) int64 {
	other := total
	for _, count := range known {
		other -= count
	}
	if other < 0 {
		return 0
	}
	return other
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

func formatMetricsOptionalTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.Format(time.RFC3339)
}
