package webhook

import (
	"fmt"
	"sort"
	"strings"
)

// 事件目录：机器名 ↔ 人话。
//
// 为什么放后端下发而不是前端写死（REQ-3732 A6）：events.go 是事件的唯一真相源，
// 前端一旦硬编码事件字符串，events.go 增删时两边就会漂。
// 页面上的事件目录、编辑抽屉里的勾选项、投递记录里的"事件"列，全部只认这里给出的 label。
//
// 守卫：TestCatalogCoversEverySupportedEvent 断言 supportedEventTypes 里每一条
// 都在 eventLabels 里有人话，缺一条就红。新增事件时会被测试逼着补文案。

// EventLabel 一条事件的人话说法，例如 requirement.status_changed → 需求状态变了。
type EventLabel struct {
	Type string `json:"type"`
	// Label 一句话说清"发生了什么"，用在列表与投递记录里。
	Label string `json:"label"`
	// Hint 什么情况下会触发，给详情抽屉用。
	Hint string `json:"hint,omitempty"`
	// Domain 所属对象的人话名（需求 / Bug / 工作项 …），供页面分组与筛选。
	Domain string `json:"domain"`
	// Action 动作的人话名（新建 / 更新 / 状态变化 / 删除 …）。
	Action string `json:"action"`
}

var eventLabels = map[string]EventLabel{
	"space.created":                     {Label: "空间已创建", Hint: "平台中新增了一个工作空间"},
	"space.updated":                     {Label: "空间信息更新", Hint: "空间的名称、描述、管理员等设置被修改"},
	"space.deleted":                     {Label: "空间已删除", Hint: "空间被删除，其下的项目与需求一并不可见"},
	"business.created":                  {Label: "业务线已创建", Hint: "空间下新增了一条业务线（含二级业务线）"},
	"business.updated":                  {Label: "业务线信息更新", Hint: "业务线的名称、描述、层级或启用状态被修改"},
	"business.deleted":                  {Label: "业务线已删除", Hint: "业务线被删除，其下的需求需重新归属"},
	"project.created":                   {Label: "项目已创建", Hint: "新建了一个项目；项目是需求的容器"},
	"project.updated":                   {Label: "项目信息更新", Hint: "项目的名称、负责人、计划交付 / 结项时间等被修改"},
	"project.members_changed":           {Label: "项目成员变更", Hint: "有成员被加入或移出项目"},
	"project.deleted":                   {Label: "项目已删除", Hint: "项目被删除"},
	"requirement.created":               {Label: "需求已创建", Hint: "新建了一条需求，此时通常尚未进入开发"},
	"requirement.updated":               {Label: "需求信息更新", Hint: "标题、描述、优先级、负责人等字段被修改"},
	"requirement.status_changed":        {Label: "需求状态变更", Hint: "例如进入测试、被退回、已完成"},
	"requirement.type_changed":          {Label: "需求类型变更", Hint: "需求在常规需求与快速优化之间切换，流程节点随之调整"},
	"requirement.relation_changed":      {Label: "需求关联关系变更", Hint: "关联需求、父子需求关系发生增删"},
	"requirement.comment_changed":       {Label: "需求评论变更", Hint: "动态区新增、编辑或删除了评论"},
	"requirement.material_link_changed": {Label: "需求素材关联变更", Hint: "需求关联的外部资料（Wiki、文档）被建立或解除"},
	"requirement.deleted":               {Label: "需求已删除", Hint: "需求被删除"},
	"bug.created":                       {Label: "Bug 已创建", Hint: "新建了一个 Bug"},
	"bug.updated":                       {Label: "Bug 信息更新", Hint: "标题、描述、严重级别、经办人、关注人等字段被修改（不含状态变更）"},
	"bug.status_changed":                {Label: "Bug 状态变更", Hint: "例如被指派、修复完成、验证通过"},
	"bug.comment_changed":               {Label: "Bug 评论变更", Hint: "动态区新增、编辑或删除了评论"},
	"bug.deleted":                       {Label: "Bug 已删除", Hint: "Bug 被删除"},
	"node.created":                      {Label: "流程节点已创建", Hint: "需求流程中新增了一个节点（如「UI设计」「代码实现」）"},
	"node.updated":                      {Label: "流程节点信息更新", Hint: "节点的名称、负责人、排期、描述等被修改（不含状态变更）"},
	"node.status_changed":               {Label: "流程节点状态变更", Hint: "需求从一个阶段流转到下一个阶段"},
	"node.deleted":                      {Label: "流程节点已删除", Hint: "流程节点被删除"},
	"task.created":                      {Label: "任务已创建", Hint: "节点下新增了一个待执行的任务（通常由 Agent 触发）"},
	"task.status_changed":               {Label: "任务状态变更", Hint: "任务开始执行、执行失败或被取消"},
	"task.completed":                    {Label: "任务已完成", Hint: "任务执行完成并产出结果"},
	"work_item.created":                 {Label: "工作项已创建", Hint: "节点下新增了一个工作项，即分配给具体人员的工作单元"},
	"work_item.updated":                 {Label: "工作项信息更新", Hint: "工作项的标题、经办人、排期、预估天数等被修改（不含状态变更）"},
	"work_item.status_changed":          {Label: "工作项状态变更", Hint: "例如开始、完成、被退回"},
	"work_item.deleted":                 {Label: "工作项已删除", Hint: "工作项被删除"},
	"artifact.created":                  {Label: "产物已创建", Hint: "上传了方案稿、PRD、测试报告等文档"},
	"artifact.updated":                  {Label: "产物已更新", Hint: "已上传的产物被替换为新版本，或元信息被修改"},
	"artifact.deleted":                  {Label: "产物已删除", Hint: "产物被删除"},
}

// LabelForEvent 返回事件的人话说法。
// 兜底返回机器名本身而不是空串——宁可页面上出现一个机器名，也不能出现空白。
func LabelForEvent(eventType string) string {
	eventType = strings.TrimSpace(eventType)
	if label, ok := eventLabels[eventType]; ok {
		return label.Label
	}
	return eventType
}

// EventCatalog 全部事件的人话表，按事件名排序，供 /catalog 下发。
func EventCatalog() []EventLabel {
	out := make([]EventLabel, 0, len(eventLabels))
	for eventType, label := range eventLabels {
		label.Type = eventType
		label.Domain, label.Action = splitEventType(eventType)
		out = append(out, label)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// SupportedEventCount 平台一共支持多少种事件。页面显示 "已勾 3 / 共 36" 用它。
func SupportedEventCount() int {
	return len(supportedEventTypes)
}

// NormalizeEventTypes 校验并按目录顺序整理一组事件名。
// 允许空集合——"建了但一个都不勾"是合法状态（D22）。
func NormalizeEventTypes(events []string) ([]string, error) {
	selected := make(map[string]struct{}, len(events))
	for _, event := range events {
		event = strings.TrimSpace(event)
		if event == "" {
			continue
		}
		if !IsSupportedEventType(event) {
			return nil, fmt.Errorf("unsupported event: %s", event)
		}
		selected[event] = struct{}{}
	}
	out := make([]string, 0, len(selected))
	for _, event := range supportedEventTypes {
		if _, ok := selected[event]; ok {
			out = append(out, event)
		}
	}
	return out, nil
}

// 领域与动作的人话名。用于页面分组与筛选，不参与任何判定逻辑。
var (
	eventDomainLabels = map[string]string{
		"space": "空间", "business": "业务线", "project": "项目",
		"requirement": "需求", "bug": "Bug", "node": "流程节点",
		"task": "任务", "work_item": "工作项", "artifact": "产物",
	}
	eventActionLabels = map[string]string{
		"created": "新建", "updated": "更新", "deleted": "删除",
		"status_changed": "状态变化", "completed": "完成",
		"members_changed": "成员变动", "relation_changed": "关联变化",
		"comment_changed": "评论变化", "material_link_changed": "资料变化",
		"type_changed": "类型变化",
	}
)

// splitEventType 把 requirement.status_changed 拆成领域与动作的人话名。
// 拆不出来就原样返回机器名——宁可显示机器名，也不显示空白。
func splitEventType(eventType string) (domain string, action string) {
	head, tail, ok := strings.Cut(strings.TrimSpace(eventType), ".")
	if !ok {
		return eventType, ""
	}
	domain = eventDomainLabels[head]
	if domain == "" {
		domain = head
	}
	action = eventActionLabels[tail]
	if action == "" {
		action = tail
	}
	return domain, action
}
