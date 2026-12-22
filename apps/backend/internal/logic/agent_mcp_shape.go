package logic

import (
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// Agent 读路由返回体的统一整形层。
//
// 人工接口的返回体是给页面用的：同一个对象带三四个 id（cardId / requirementNodeId /
// nodeId 指的都是同一行）、id 后面不跟名字、状态只有枚举码没有中文、长文本一次全给。
// 页面知道该拿哪个、该怎么显示；模型不知道——它只能全都读进去，然后在里面挑一个用，
// 挑错了也不会报错，只会答错。
//
// 所以 Agent 路由一律不复用人工返回体，全部经过这里整形，规则只有五条：
//
//  1. 一个对象只给一个 id。节点对外只有 node_id + node_code，绝不输出
//     cardId / requirementNodeId ——它们和 node_id 是同一行的三种叫法。
//  2. 给了 id 就必须给名字或编号。光给一串 uuid，模型没法向用户复述自己在说哪个东西。
//  3. 枚举码与中文标签同时给。只给 in_progress，模型要么直接念给用户，要么自己猜一个译法。
//  4. 长文本按需取，默认段不含正文类字段。
//  5. UI 形状不直接外泄：看板那种"列 → 分组 → 卡片"的三层结构摊平成行 + 分组键。
//
// 这一层只做形状，不做权限也不做业务判断——那两件事在各自的 logic 里，与人工路径同源。

// 引用与节点的对外形状定义在 types 包（AgentRefView / AgentNodeRefView），
// 这里只负责把各处零散的后端结构装进那两个形状里。

// AgentStatus 是规则 3 的载体：枚举码与中文标签同时给。
type AgentStatus struct {
	Status string `json:"status"`
	Label  string `json:"status_label,omitempty"`
}

func agentUserRef(id, name string) *types.AgentRefView {
	return agentRefOrNil(&types.AgentRefView{ID: strings.TrimSpace(id), Name: strings.TrimSpace(name)})
}

func agentTitledRef(id, no, title string) *types.AgentRefView {
	return agentRefOrNil(&types.AgentRefView{
		ID:    strings.TrimSpace(id),
		No:    strings.TrimSpace(no),
		Title: strings.TrimSpace(title),
	})
}

// agentRefOrNil 把"什么都没有"的引用变成 nil。
// 返回 {"id":""} 比不返回更糟：模型会当成一个真实存在、只是名字没查到的对象。
func agentRefOrNil(ref *types.AgentRefView) *types.AgentRefView {
	if ref == nil {
		return nil
	}
	if ref.ID == "" && ref.Name == "" && ref.No == "" && ref.Title == "" {
		return nil
	}
	return ref
}

func agentNodeRefOf(nodeID, nodeCode, title string) *types.AgentNodeRefView {
	ref := &types.AgentNodeRefView{
		NodeID:   strings.TrimSpace(nodeID),
		NodeCode: strings.TrimSpace(nodeCode),
		Title:    strings.TrimSpace(title),
	}
	if ref.NodeID == "" && ref.NodeCode == "" {
		return nil
	}
	return ref
}

// agentWorkItemStatusLabel 工作项状态的中文标签（列表口径）。
// 这套状态没有进 queryengine/enums 的静态枚举表（那张表目前只覆盖需求/Bug/项目），
// 与 lifecycle_task_management.go 里的同类映射一样就近维护。
//
// 注意：**工作台看板那四列不用这张表**——页面看板有自己的列名（待处理/处理中/待完成/
// 已完成，见 apps/frontend/src/views/workbench/board/boardModel.ts），与这里的列表用词
// 不是一套。看板走 agentBoardColumnLabel。原先这行注释写"口径以工作台页面为准"，
// 但 part=board 报给模型的是"待评审"，而页面上那一列叫"待完成"，页面里根本没有
// "待评审"这个词——模型照着复述，用户在页面上找不到（2026-09-19 MCP 周审查 D8）。
func agentWorkItemStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "todo", "not_started":
		return "待开始"
	case "in_progress", "running", "doing":
		return "进行中"
	case "pending_review":
		return "待评审"
	case "blocked":
		return "阻塞中"
	case "completed", "done", "success":
		return "已完成"
	case "skipped":
		return "已跳过"
	case "cancelled", "stopped", "terminated":
		return "已取消"
	case "failed", "error":
		return "执行失败"
	default:
		return ""
	}
}

// agentNodeStatusLabel 需求节点状态的中文标签，口径以需求详情页流程条为准。
func agentNodeStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "not_started":
		return "待开始"
	case "active", "in_progress", "running":
		return "进行中"
	case "blocked":
		return "阻塞中"
	case "done", "completed":
		return "已完成"
	case "skipped":
		return "已跳过"
	case "terminated":
		return "已终止"
	default:
		return ""
	}
}

func agentWorkItemStatus(status string) AgentStatus {
	value := strings.TrimSpace(status)
	return AgentStatus{Status: value, Label: agentWorkItemStatusLabel(value)}
}

func agentNodeStatus(status string) AgentStatus {
	value := strings.TrimSpace(status)
	return AgentStatus{Status: value, Label: agentNodeStatusLabel(value)}
}

// agentStringValue 把后端惯用的 *string 摊成字符串；nil 与空串对模型是一回事。
func agentStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

// agentPageSize 统一分页口径：0 或负数取默认值，超过上限截到上限。
// 上限不是业务规则而是上下文预算——一次塞几百行进模型，后面的推理就没地方放了。
func agentPageSize(requested, fallback, max int) int {
	if requested <= 0 {
		requested = fallback
	}
	if requested > max {
		return max
	}
	return requested
}

// agentBoardColumnLabel 工作台看板四列的列名，逐字对齐页面
// （apps/frontend/src/views/workbench/board/boardModel.ts 的 BOARD_COLUMNS）。
// 模型把列名复述给用户时，用户要能在页面上照着找到同名的那一列。
func agentBoardColumnLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending":
		return "待处理"
	case "in_progress":
		return "处理中"
	case "pending_review":
		// 页面上的解释是"已产出交付物，等待验收"，不是"等人评审"。
		return "待完成"
	case "completed":
		return "已完成"
	default:
		// 看板只有这四列；出现别的状态说明上游变了，退回列表口径而不是编一个。
		return agentWorkItemStatusLabel(status)
	}
}
