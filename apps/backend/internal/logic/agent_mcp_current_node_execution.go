package logic

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

// 当前节点的执行面（2026-09-11）。
//
// 背景：需求详情页把"前驱都完成的下一个节点"额外显示成进行中，而平台真正的口径是
// "节点下有任务进行中或部分任务已完成，节点为进行中"（syncNodeStatusFromWorkItems 实现这条联动）。
// 于是 MCP 返回的 pending 与页面的蓝色对不上，被反馈成"AI 回答不准"。
//
// 只给一个状态码，模型只能在"正在开发"和"未启动"之间二选一，两种说法都会被挑错。
// 这里把任务执行情况与排期一并给出，模型才能如实回答"到了哪一步、有没有开工、
// 按计划什么时候做"。
//
// 取数只发一条聚合查询，不依赖调用方是否在 include_sections 里点了 nodes / work_items
// ——那两段是可选的，execution 是回答上述问题的必需项，不能因为没点就变成 0。

// agentCurrentNodeExecutionRow 一次聚合查询返回节点执行、排期跨度及逐任务经办人。
type agentCurrentNodeExecutionRow struct {
	StartedAt       sql.NullTime   `gorm:"column:started_at"`
	TasksTotal      int            `gorm:"column:tasks_total"`
	TasksPending    int            `gorm:"column:tasks_pending"`
	TasksInProgress int            `gorm:"column:tasks_in_progress"`
	TasksCompleted  int            `gorm:"column:tasks_completed"`
	PlannedStart    sql.NullTime   `gorm:"column:planned_start"`
	PlannedEnd      sql.NullTime   `gorm:"column:planned_end"`
	NodeCode        sql.NullString `gorm:"column:node_code"`
	Tasks           []byte         `gorm:"column:tasks"`
}

// buildAgentCurrentNodeDetail 组装当前节点明细。flowNodes 里 IsCurrent 的那一项是权威入口
// （与页面流程条同源）；phases 用来把标题还原成真实节点的 id 与 code。
// 当前节点是审查虚拟节点时不查库：它不对应 requirement_nodes 的行，其状态本身就来自
// 审查工作项，再查一遍任务计数没有意义。
func (l *AgentMCPLogic) buildAgentCurrentNodeDetail(
	title, status string,
	phases []types.AgentPhaseSummary,
	flowNodes []types.AgentFlowNodeSummary,
) *types.AgentCurrentNodeDetail {
	if strings.TrimSpace(title) == "" {
		return nil
	}
	detail := &types.AgentCurrentNodeDetail{
		Title:       title,
		Status:      status,
		StatusLabel: agentNodeStatusLabel(status),
		Execution:   types.AgentNodeExecutionStat{},
	}
	for _, node := range flowNodes {
		if node.IsCurrent {
			detail.IsReviewNode = node.IsReviewNode
			break
		}
	}
	if detail.IsReviewNode {
		return detail
	}
	for _, phase := range phases {
		for _, card := range phase.Cards {
			if card.Name == title {
				detail.NodeID = strings.TrimSpace(card.ID)
				detail.NodeCode = strings.TrimSpace(card.Code)
				break
			}
		}
	}
	if detail.NodeID == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return detail
	}

	var row agentCurrentNodeExecutionRow
	// work_items.requirement_node_id 是 varchar、requirement_nodes.id 是 uuid，必须显式 ::text
	// 才能比（2026-09-11 在别处踩过 operator does not exist: uuid = character varying）。
	// 审查类工作项排除在外：它们属于审查流程，不代表这一节点"有没有人在做事"。
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT n.started_at,
		       n.node_code,
		       count(wi.id)                                                        AS tasks_total,
		       count(wi.id) FILTER (WHERE wi.status = 'pending')                   AS tasks_pending,
		       count(wi.id) FILTER (WHERE wi.status = 'in_progress')               AS tasks_in_progress,
		       count(wi.id) FILTER (WHERE wi.status = 'completed')                 AS tasks_completed,
		       min(wi.planned_start_at)                                            AS planned_start,
		       max(wi.planned_end_at)                                              AS planned_end,
		       COALESCE(jsonb_agg(jsonb_build_object(
		         'id', wi.id, 'title', wi.title, 'status', wi.status,
		         'assignee_user_id', COALESCE(wi.assignee_user_id, ''),
		         'assignee_name', COALESCE(u.username, ''),
		         'planned_start', COALESCE(to_char(wi.planned_start_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD'), ''),
		         'planned_end', COALESCE(to_char(wi.planned_end_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD'), '')
		       ) ORDER BY wi.created_at, wi.id) FILTER (WHERE wi.id IS NOT NULL), '[]'::jsonb) AS tasks
		FROM requirement_nodes n
		LEFT JOIN work_items wi
		       ON wi.requirement_node_id::text = n.id::text
		      AND wi.deleted_at IS NULL
		      AND wi.work_item_type <> ?
		LEFT JOIN users u ON u.id::text = wi.assignee_user_id AND u.deleted_at IS NULL
		WHERE n.id = ? AND n.deleted_at IS NULL
		GROUP BY n.started_at, n.node_code
	`, review.WorkItemTypeReview, detail.NodeID).Scan(&row).Error
	if err != nil {
		// fail-open：执行统计取不到不该让整个 context 失败，退化成"只有状态没有证据"，
		// 与 resolveAgentCurrentFlowNode 对审查项查询失败的处理原则一致。
		return detail
	}
	detail.Execution = types.AgentNodeExecutionStat{
		TasksTotal:      row.TasksTotal,
		TasksPending:    row.TasksPending,
		TasksInProgress: row.TasksInProgress,
		TasksCompleted:  row.TasksCompleted,
	}
	if row.StartedAt.Valid {
		detail.StartedAt = types.FormatTime(row.StartedAt.Time)
	}
	if row.PlannedStart.Valid {
		detail.PlannedStart = agentWorkItemScheduleDate(row.PlannedStart)
	}
	if row.PlannedEnd.Valid {
		detail.PlannedEnd = agentWorkItemScheduleDate(row.PlannedEnd)
	}
	if len(row.Tasks) > 0 {
		_ = json.Unmarshal(row.Tasks, &detail.Tasks)
	}
	if detail.NodeCode == "" && row.NodeCode.Valid {
		detail.NodeCode = strings.TrimSpace(row.NodeCode.String)
	}
	return detail
}

var agentScheduleLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

// 与主站 workItemScheduleDate.ts 同口径，排期是东八区日历日期。
func agentWorkItemScheduleDate(value sql.NullTime) string {
	if !value.Valid || value.Time.IsZero() {
		return ""
	}
	return value.Time.In(agentScheduleLocation).Format(types.TimeFormatDate)
}
