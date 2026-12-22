package logic

import (
	"testing"
)

// 2026-09-19 MCP 周审查 D8：part=board 报给模型的列名，必须与页面看板逐字一致。
// 页面列名见 apps/frontend/src/views/workbench/board/boardModel.ts 的 BOARD_COLUMNS。
// 此前报的是「待开始/进行中/待评审/已完成」，其中"待评审"页面上根本没有——
// 那一列叫"待完成"（解释是"已产出交付物，等待验收"），模型复述后用户照着找不到。
func TestBoardColumnLabelsMatchThePage(t *testing.T) {
	for status, want := range map[string]string{
		"pending":        "待处理",
		"in_progress":    "处理中",
		"pending_review": "待完成",
		"completed":      "已完成",
	} {
		if got := agentBoardColumnLabel(status); got != want {
			t.Fatalf("看板列 %q 的列名 = %q，页面上叫 %q", status, got, want)
		}
	}
	// 看板只有四列；冒出别的状态退回列表口径，不编一个新词。
	if got := agentBoardColumnLabel("blocked"); got != agentWorkItemStatusLabel("blocked") {
		t.Fatalf("非看板状态应退回列表口径：%q", got)
	}
	// 列表口径本身不动——它服务的是工作项列表，与看板不是一套用词。
	if got := agentWorkItemStatusLabel("pending_review"); got != "待评审" {
		t.Fatalf("列表口径被改了：%q", got)
	}
}

// 同一轮审查 D8 原有一条守卫，守的是「角色协同确认没有 Agent 侧读写」时的错误话术。
// 2026-09-22 第三轮 P0 把读写补上了，那条守卫的前提不再成立，已整体搬到
// agent_mcp_collaboration_test.go——守的东西换成了新行为，不是删掉不守。
