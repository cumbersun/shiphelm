package logic

import (
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestResolveAgentReviewFlowNodeStatus(t *testing.T) {
	cases := []struct {
		name         string
		items        []agentReviewFlowRow
		anchorStatus string
		expectStatus string
	}{
		{
			name:         "no items → pending",
			items:        nil,
			anchorStatus: "done",
			expectStatus: "pending",
		},
		{
			name: "any item in_progress → active",
			items: []agentReviewFlowRow{
				{Status: sql.NullString{String: "waiting_confirm", Valid: true}},
				{Status: sql.NullString{String: "in_progress", Valid: true}},
			},
			anchorStatus: "done",
			expectStatus: "active",
		},
		{
			name: "all completed, anchor not rolled back → done",
			items: []agentReviewFlowRow{
				{Status: sql.NullString{String: "completed", Valid: true}},
			},
			anchorStatus: "done",
			expectStatus: "done",
		},
		{
			name: "all completed but anchor rolled back to active → active",
			items: []agentReviewFlowRow{
				{Status: sql.NullString{String: "done", Valid: true}},
			},
			anchorStatus: "active",
			expectStatus: "active",
		},
		{
			name: "all reviews completed but UI task keeps anchor active → done",
			items: []agentReviewFlowRow{
				{Status: sql.NullString{String: "done", Valid: true}, AnchorHasIncomplete: sql.NullBool{Bool: true, Valid: true}},
			},
			anchorStatus: "active",
			expectStatus: "done",
		},
		{
			name: "mixed pending/completed, none active → pending",
			items: []agentReviewFlowRow{
				{Status: sql.NullString{String: "pending", Valid: true}},
				{Status: sql.NullString{String: "completed", Valid: true}},
			},
			anchorStatus: "done",
			expectStatus: "pending",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveAgentReviewFlowNodeStatus(tc.items, tc.anchorStatus)
			if got != tc.expectStatus {
				t.Fatalf("resolveAgentReviewFlowNodeStatus() = %q, want %q", got, tc.expectStatus)
			}
		})
	}
}

// T87 复现场景：需求提出（start_1）已完成，需求信息审查工作项仍 in_progress，
// 需求方案设计（research_1）状态是 pending——页面详情页流程条应高亮"需求信息审查"，
// 不是"研究阶段"（current_phase_code）也不是"需求方案设计"（下一个真实节点）。
func TestResolveAgentCurrentFlowNodeMatchesPageWhenInfoReviewBlocking(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	phases := []types.AgentPhaseSummary{
		{
			Code: "START",
			Cards: []types.AgentCardSummary{
				{ID: "node-start-1", Code: "start_1", Name: "需求提出", Status: "done"},
			},
		},
		{
			Code: "RESEARCH",
			Cards: []types.AgentCardSummary{
				{ID: "node-research-1", Code: "research_1", Name: "需求方案设计", Status: "pending"},
			},
		},
	}

	mock.ExpectQuery(`(?is)SELECT wi\.status,.*review_type.*display_in_flow.*FROM work_items wi.*WHERE wi\.requirement_id = \$1 AND wi\.work_item_type = \$2 AND wi\.deleted_at IS NULL`).
		WithArgs("req-2059", "review").
		WillReturnRows(sqlmock.NewRows([]string{"status", "review_type", "display_in_flow"}).
			AddRow("in_progress", "REQUIREMENT_INFO_REVIEW", true))

	title, status, _ := resolveAgentCurrentFlowNode(logicSvc.ctx, logicSvc.svcCtx, "req-2059", phases)
	if title != "需求信息审查" || status != "active" {
		t.Fatalf("resolveAgentCurrentFlowNode() = (%q, %q), want (需求信息审查, active)", title, status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 信息审查已完成、质量审查还没开始时，当前节点应落在真实节点"需求方案设计"上
// （信息审查虚拟节点已终态，跳过它，落到下一个未完成的真实节点）。
func TestResolveAgentCurrentFlowNodeFallsThroughCompletedReviewToNextRealNode(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	phases := []types.AgentPhaseSummary{
		{
			Cards: []types.AgentCardSummary{
				{Code: "start_1", Name: "需求提出", Status: "done"},
			},
		},
		{
			Cards: []types.AgentCardSummary{
				{Code: "research_1", Name: "需求方案设计", Status: "pending"},
			},
		},
	}

	mock.ExpectQuery(`(?is)SELECT wi\.status,.*FROM work_items wi.*`).
		WithArgs("req-2059", "review").
		WillReturnRows(sqlmock.NewRows([]string{"status", "review_type", "display_in_flow"}).
			AddRow("completed", "REQUIREMENT_INFO_REVIEW", true))

	title, status, _ := resolveAgentCurrentFlowNode(logicSvc.ctx, logicSvc.svcCtx, "req-2059", phases)
	if title != "需求方案设计" || status != "pending" {
		t.Fatalf("resolveAgentCurrentFlowNode() = (%q, %q), want (需求方案设计, pending)", title, status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// displayInFlow=false 的审查项不应被插入流程序列——直接跳过到下一个真实节点。
func TestResolveAgentCurrentFlowNodeSkipsReviewHiddenFromFlow(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	phases := []types.AgentPhaseSummary{
		{
			Cards: []types.AgentCardSummary{
				{Code: "start_1", Name: "需求提出", Status: "done"},
			},
		},
		{
			Cards: []types.AgentCardSummary{
				{Code: "research_1", Name: "需求方案设计", Status: "active"},
			},
		},
	}

	mock.ExpectQuery(`(?is)SELECT wi\.status,.*FROM work_items wi.*`).
		WithArgs("req-2059", "review").
		WillReturnRows(sqlmock.NewRows([]string{"status", "review_type", "display_in_flow"}).
			AddRow("in_progress", "REQUIREMENT_INFO_REVIEW", false))

	title, status, _ := resolveAgentCurrentFlowNode(logicSvc.ctx, logicSvc.svcCtx, "req-2059", phases)
	if title != "需求方案设计" || status != "active" {
		t.Fatalf("resolveAgentCurrentFlowNode() = (%q, %q), want (需求方案设计, active)", title, status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 全部真实节点+审查虚拟节点都已终态 → 返回"已完成"，不是空字符串。
func TestResolveAgentCurrentFlowNodeAllTerminalReturnsCompleted(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	phases := []types.AgentPhaseSummary{
		{
			Cards: []types.AgentCardSummary{
				{Code: "start_1", Name: "需求提出", Status: "done"},
				{Code: "verify_1", Name: "需求验收", Status: "done"},
			},
		},
	}

	mock.ExpectQuery(`(?is)SELECT wi\.status,.*FROM work_items wi.*`).
		WithArgs("req-2059", "review").
		WillReturnRows(sqlmock.NewRows([]string{"status", "review_type", "display_in_flow"}))

	title, status, _ := resolveAgentCurrentFlowNode(logicSvc.ctx, logicSvc.svcCtx, "req-2059", phases)
	if title != "已完成" || status != "done" {
		t.Fatalf("resolveAgentCurrentFlowNode() = (%q, %q), want (已完成, done)", title, status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 查询审查工作项失败时 fail-open：只用真实节点兜底，不让整个 context 工具报错。
func TestResolveAgentCurrentFlowNodeFailsOpenOnQueryError(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	phases := []types.AgentPhaseSummary{
		{
			Cards: []types.AgentCardSummary{
				{Code: "start_1", Name: "需求提出", Status: "active"},
			},
		},
	}

	mock.ExpectQuery(`(?is)SELECT wi\.status,.*FROM work_items wi.*`).
		WithArgs("req-2059", "review").
		WillReturnError(sqlmock.ErrCancelled)

	title, status, _ := resolveAgentCurrentFlowNode(logicSvc.ctx, logicSvc.svcCtx, "req-2059", phases)
	if title != "需求提出" || status != "active" {
		t.Fatalf("resolveAgentCurrentFlowNode() = (%q, %q), want (需求提出, active)", title, status)
	}
}

// T102（Abee 回答"当前阶段"与页面显示不一致/错位）：flow_nodes 必须是与 current_node_title
// 同源的完整序列——把审查虚拟节点按锚点插在真实节点之间，而不是只返回第一个未完成节点就把
// 剩下的序列丢掉。这样列"流程明细"时才不会退化回不含审查节点的 phases[].cards。
func TestResolveAgentCurrentFlowNodeReturnsFullSequenceIncludingReviewNode(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	phases := []types.AgentPhaseSummary{
		{
			Code: "START",
			Cards: []types.AgentCardSummary{
				{Code: "start_1", Name: "需求提出", Status: "done"},
			},
		},
		{
			Code: "RESEARCH",
			Cards: []types.AgentCardSummary{
				{Code: "research_1", Name: "需求方案设计", Status: "pending"},
			},
		},
	}

	mock.ExpectQuery(`(?is)SELECT wi\.status,.*FROM work_items wi.*`).
		WithArgs("req-2059", "review").
		WillReturnRows(sqlmock.NewRows([]string{"status", "review_type", "display_in_flow"}).
			AddRow("in_progress", "REQUIREMENT_INFO_REVIEW", true))

	_, _, flowNodes := resolveAgentCurrentFlowNode(logicSvc.ctx, logicSvc.svcCtx, "req-2059", phases)

	// 2026-09-11 起每个节点还带中文标签，并标出当前节点（第一个未完成的那个，
	// 这里是进行中的信息审查虚拟节点）——模型不必自己翻译状态码、也不必自己找当前节点。
	want := []types.AgentFlowNodeSummary{
		{Title: "需求提出", Status: "done", StatusLabel: "已完成"},
		{Title: "需求信息审查", Status: "active", StatusLabel: "进行中", IsCurrent: true, IsReviewNode: true},
		{Title: "需求方案设计", Status: "pending", StatusLabel: "待开始"},
	}
	if len(flowNodes) != len(want) {
		t.Fatalf("flowNodes=%+v, want len=%d", flowNodes, len(want))
	}
	for i, node := range flowNodes {
		if node != want[i] {
			t.Fatalf("flowNodes[%d]=%+v, want %+v (完整序列必须含审查节点，且插在正确位置——这正是页面"+
				"流程条与 current_node_title 保持一致的依据，不能只返回结论用的第一个未完成节点)", i, node, want[i])
		}
	}
}
