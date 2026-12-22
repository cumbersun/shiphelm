package logic

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// readAgentSourceFile 读取本包源码，供 SQL 形状断言用。
func readAgentSourceFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

// 2026-09-11 线上反馈「MCP 说待办、页面显示进行中」的修复。
// 平台口径：节点下有任务进行中或部分任务已完成，节点为进行中。所以 current_node_status=pending
// 的正确含义是"流程已流转到这一节点、还没有任务启动或完成"，模型必须能把它和"没进展"区分开。

func testAgentPhasesForCurrentNode() []types.AgentPhaseSummary {
	return []types.AgentPhaseSummary{
		{ID: "ph-1", Code: "START", Name: "启动", Cards: []types.AgentCardSummary{
			{ID: "node-start", Code: "start_1", Name: "需求提出", Status: "done"},
		}},
		{ID: "ph-2", Code: "DESIGN", Name: "设计", Cards: []types.AgentCardSummary{
			{ID: "node-dev", Code: "design_2", Name: "需求开发", Status: "pending"},
		}},
	}
}

func TestAgentFlowNodesCarryLabelAndMarkCurrent(t *testing.T) {
	t.Parallel()
	sequence := []types.AgentFlowNodeSummary{
		{Title: "需求提出", Status: "done", StatusLabel: agentNodeStatusLabel("done")},
		{Title: "需求开发", Status: "pending", StatusLabel: agentNodeStatusLabel("pending"), IsCurrent: true},
		{Title: "需求验收", Status: "pending", StatusLabel: agentNodeStatusLabel("pending")},
	}
	// 标签取自共享词表 agentNodeStatusLabel，不在本次擅自改动
	// （它被排期等其它读工具复用；"待开始/待启动/未启动"三方用词统一是另一件事）。
	if sequence[0].StatusLabel != "已完成" || sequence[1].StatusLabel != "待开始" {
		t.Fatalf("状态标签要与共享词表一致：%+v", sequence)
	}
	current := 0
	for _, node := range sequence {
		if node.IsCurrent {
			current++
		}
	}
	if current != 1 {
		t.Fatalf("流程里有且只有一个当前节点，得到 %d", current)
	}
}

// 当前节点是真实节点、且其下任务一个都没启动——这正是 REQ-3465 的形态：
// 页面蓝色，但平台没有任何开工记录。此时不能报成"正在开发"。
func TestBuildCurrentNodeDetailKeepsReviewNodeWithoutQuery(t *testing.T) {
	t.Parallel()
	logic := &AgentMCPLogic{}
	flow := []types.AgentFlowNodeSummary{
		{Title: "需求提出", Status: "done"},
		{Title: "需求信息审查", Status: "active", IsCurrent: true, IsReviewNode: true},
	}
	detail := logic.buildAgentCurrentNodeDetail("需求信息审查", "active", testAgentPhasesForCurrentNode(), flow)
	if detail == nil {
		t.Fatal("当前节点存在时必须返回明细")
	}
	if !detail.IsReviewNode {
		t.Fatalf("审查虚拟节点要标出来：%+v", detail)
	}
	// 审查虚拟节点不对应 requirement_nodes 的行，不查库，也就不该有 node_id。
	if detail.NodeID != "" || detail.NodeCode != "" {
		t.Fatalf("审查虚拟节点不应有真实节点标识：%+v", detail)
	}
	if detail.StatusLabel != "进行中" {
		t.Fatalf("状态标签错：%+v", detail)
	}
}

func TestBuildCurrentNodeDetailResolvesRealNodeIdentity(t *testing.T) {
	t.Parallel()
	// svcCtx 为 nil：走到"解析出节点标识后、查库前"就返回，正好验证标识解析这一段。
	logic := &AgentMCPLogic{}
	flow := []types.AgentFlowNodeSummary{
		{Title: "需求提出", Status: "done"},
		{Title: "需求开发", Status: "pending", IsCurrent: true},
	}
	detail := logic.buildAgentCurrentNodeDetail("需求开发", "pending", testAgentPhasesForCurrentNode(), flow)
	if detail == nil {
		t.Fatal("expected detail")
	}
	if detail.NodeID != "node-dev" || detail.NodeCode != "design_2" {
		t.Fatalf("真实节点要还原出 id 与 code：%+v", detail)
	}
	if detail.IsReviewNode {
		t.Fatalf("真实节点不该被标成审查节点：%+v", detail)
	}
	// 关键是必须有标签、且不是模型自己翻译出来的"待办"。
	if detail.StatusLabel != "待开始" {
		t.Fatalf("pending 的标签应取共享词表的「待开始」：%q", detail.StatusLabel)
	}
	// 计数字段即使没查到也必须出现（0 是有意义的答案："一个任务都没启动"），
	// 不能因为 omitempty 消失让模型以为"没有这个信息"。
	encoded, _ := json.Marshal(detail)
	for _, key := range []string{`"tasks_total"`, `"tasks_pending"`, `"tasks_in_progress"`, `"tasks_completed"`} {
		if !strings.Contains(string(encoded), key) {
			t.Fatalf("执行计数字段不能被省略：%s 不在 %s 里", key, encoded)
		}
	}
}

func TestBuildCurrentNodeDetailReturnsNilWhenNoCurrentNode(t *testing.T) {
	t.Parallel()
	logic := &AgentMCPLogic{}
	if detail := logic.buildAgentCurrentNodeDetail("", "", testAgentPhasesForCurrentNode(), nil); detail != nil {
		t.Fatalf("没有当前节点时不返回明细，得到 %+v", detail)
	}
}

// SQL 形状断言。纯函数单测全绿也挡不住运行时 42883 / uuid=varchar 这类错误
// （2026-09-11 刚踩过），所以把关键片段钉死在测试里。
func TestCurrentNodeExecutionQueryShape(t *testing.T) {
	t.Parallel()
	source := readAgentSourceFile(t, "agent_mcp_current_node_execution.go")
	for _, fragment := range []string{
		// work_items.requirement_node_id 是 varchar、requirement_nodes.id 是 uuid，必须显式转型
		"wi.requirement_node_id::text = n.id::text",
		// 审查类工作项不代表这一节点有没有人在做事
		"wi.work_item_type <> ?",
		// 软删除的任务不能计入
		"wi.deleted_at IS NULL",
		"FILTER (WHERE wi.status = 'in_progress')",
		"FILTER (WHERE wi.status = 'pending')",
		"FILTER (WHERE wi.status = 'completed')",
	} {
		if !strings.Contains(source, fragment) {
			t.Fatalf("执行统计 SQL 缺少关键片段：%s", fragment)
		}
	}
	// LEFT JOIN 而不是 INNER：没有任务的节点也要返回（tasks_total=0 是有效答案）。
	if !strings.Contains(source, "LEFT JOIN work_items wi") {
		t.Fatal("必须用 LEFT JOIN，否则无任务的节点会整行消失")
	}
}
