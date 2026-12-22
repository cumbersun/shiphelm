package logic

import (
	"reflect"
	"strings"
	"testing"
)

// 按字段性质分类，不一刀切：短值从→到、长文只说有修改、单人从谁到谁、人员集合写增删。
func TestBuildWebhookChangesClassifiesByFieldNature(t *testing.T) {
	before := map[string]any{
		"status": "reopened", "severity": "major", "title": "旧标题",
		"description":    "很长很长的描述" + string(make([]rune, 0)),
		"assigneeUserId": "u1", "assigneeName": "张三",
		"watchers":  []any{map[string]any{"id": "w1", "name": "王五"}, map[string]any{"id": "w2", "name": "赵六"}},
		"members":   []any{map[string]any{"roleKey": "PD", "roleName": "PD", "users": []any{map[string]any{"userId": "p1", "username": "PD甲"}}}},
		"updatedAt": "2026-01-01", "id": "b1", "avatarUrl": "x",
	}
	after := map[string]any{
		"status": "suspended", "severity": "critical", "title": "新标题",
		"description":    "很长很长的描述又加了一句",
		"assigneeUserId": "u2", "assigneeName": "李四",
		"watchers":  []any{map[string]any{"id": "w2", "name": "赵六"}, map[string]any{"id": "w3", "name": "钱七"}},
		"members":   []any{map[string]any{"roleKey": "PD", "roleName": "PD", "users": []any{map[string]any{"userId": "p1", "username": "PD甲"}, map[string]any{"userId": "p2", "username": "PD乙"}}}},
		"updatedAt": "2026-02-02", "id": "b1", "avatarUrl": "y",
	}
	changes := buildWebhookChanges("bug", before, after)

	if c := changes["status"]; c.Kind != "value" || c.FromLabel != "重新打开" || c.ToLabel != "已挂起" {
		t.Fatalf("状态：%+v", c)
	}
	if c := changes["severity"]; c.Kind != "value" || c.From != "major" || c.To != "critical" {
		t.Fatalf("严重级别：%+v", c)
	}
	if c := changes["title"]; c.Kind != "value" || c.From != "旧标题" || c.To != "新标题" {
		t.Fatalf("标题：%+v", c)
	}
	if c := changes["description"]; c.Kind != "text" || !c.Changed || c.From != nil || c.To != nil || c.Delta <= 0 {
		t.Fatalf("描述必须只说有修改、不带内容：%+v", c)
	}
	if c := changes["assignee"]; c.Kind != "person" || c.From.(personRef).Name != "张三" || c.To.(personRef).Name != "李四" {
		t.Fatalf("经办人：%+v", c)
	}
	if c := changes["watchers"]; c.Kind != "people" || !reflect.DeepEqual(c.Added, []personRef{{ID: "w3", Name: "钱七"}}) || !reflect.DeepEqual(c.Removed, []personRef{{ID: "w1", Name: "王五"}}) {
		t.Fatalf("关注人增删：%+v", c)
	}
	if c := changes["members.PD"]; c.Kind != "people" || c.Label != "PD" || len(c.Added) != 1 || c.Added[0].Name != "PD乙" || len(c.Removed) != 0 {
		t.Fatalf("成员按角色：%+v", c)
	}
	for _, noise := range []string{"updatedAt", "id", "avatarUrl"} {
		if _, has := changes[noise]; has {
			t.Fatalf("噪音字段 %s 不该进 changes", noise)
		}
	}
}

func TestBuildWebhookChangesEmptyWhenNothingChanged(t *testing.T) {
	snap := map[string]any{"status": "new", "title": "t", "description": "d", "assigneeUserId": "u1"}
	if got := buildWebhookChanges("bug", snap, snap); len(got) != 0 {
		t.Fatalf("没变化不该有 changes：%v", got)
	}
	if got := buildWebhookChanges("bug", nil, snap); len(got) != 0 {
		t.Fatal("没有上一条快照不该编 changes")
	}
}

// 群里和页面上是同一句话；状态永远第一行；描述不贴内容。
func TestRenderWebhookChangeLines(t *testing.T) {
	changes := map[string]webhookChange{
		"description": {Kind: "text", Label: "描述", Changed: true, Delta: 120},
		"status":      {Kind: "value", Label: "状态", From: "reopened", To: "suspended", FromLabel: "重新打开", ToLabel: "已挂起"},
		"assignee":    {Kind: "person", Label: "经办人", From: personRef{ID: "u1", Name: "张三"}, To: personRef{ID: "u2", Name: "李四"}},
		"watchers":    {Kind: "people", Label: "关注人", Added: []personRef{{ID: "w3", Name: "钱七"}}, Removed: []personRef{{ID: "w1", Name: "王五"}}},
		"owner":       {Kind: "person", Label: "负责人", To: personRef{ID: "o1", Name: "周八"}},
	}
	got := renderWebhookChangeLines(changes)
	want := []string{
		"状态：重新打开 → 已挂起",
		"关注人：+钱七 −王五",
		"描述：有修改（+120 字）",
		"经办人：张三 → 李四",
		"负责人：（空） → 周八",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

// 按 36 个事件的真实快照键补的字段：Bug 的分类枚举与所属端集合、需求/项目的日期与布尔、任务的长文。
func TestBuildWebhookChangesCoversAuditedFields(t *testing.T) {
	before := map[string]any{"bugType": "functional", "discoveryPhase": "test", "clientType": []any{"web", "ios"}, "reproducible": "occasional",
		"expectedGoLive": "2026-10-01", "isUrgent": false, "plannedDeliveryDate": "2026-10-10", "estimateDays": float64(3), "resultSummary": "旧摘要", "errorMessage": ""}
	after := map[string]any{"bugType": "ui", "discoveryPhase": "test", "clientType": []any{"web", "android"}, "reproducible": "consistent",
		"expectedGoLive": "2026-10-15", "isUrgent": true, "plannedDeliveryDate": "2026-10-10", "estimateDays": float64(5), "resultSummary": "新摘要更长了", "errorMessage": "boom"}
	changes := buildWebhookChanges("bug", before, after)
	want := map[string]string{"bugType": "value", "clientType": "values", "reproducible": "value", "expectedGoLive": "value", "isUrgent": "value", "estimateDays": "value", "resultSummary": "text", "errorMessage": "text"}
	for field, kind := range want {
		if c, ok := changes[field]; !ok || c.Kind != kind {
			t.Fatalf("%s 应为 %s，got %+v", field, kind, changes[field])
		}
	}
	for _, unchanged := range []string{"discoveryPhase", "plannedDeliveryDate"} {
		if _, has := changes[unchanged]; has {
			t.Fatalf("%s 没变不该出现", unchanged)
		}
	}
	if c := changes["clientType"]; len(c.AddedValues) != 1 || c.AddedValues[0].Value != "android" || len(c.RemovedValues) != 1 || c.RemovedValues[0].Value != "ios" {
		t.Fatalf("所属端集合增删：%+v", c)
	}
	if c := changes["isUrgent"]; c.From != "否" || c.To != "是" {
		t.Fatalf("布尔要显示成是/否：%+v", c)
	}
	if c := changes["estimateDays"]; c.From != "3" || c.To != "5" {
		t.Fatalf("数字要显示成整数：%+v", c)
	}
	lines := renderWebhookChangeLines(changes)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"所属端：+", "−", "是否紧急：否 → 是", "结果摘要：有修改", "错误信息：有修改（+4 字）"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("渲染缺 %q：\n%s", want, joined)
		}
	}
}

// 缺键不比：node.created 带 priority、node.status_changed 不带，不能编出"优先级：P2 → "。
func TestBuildWebhookChangesSkipsKeysMissingFromEitherSnapshot(t *testing.T) {
	before := map[string]any{"priority": "P2", "status": "pending", "assigneeUserId": "u1", "assigneeName": "甲", "watchers": []any{map[string]any{"id": "u1"}}}
	after := map[string]any{"status": "done"}
	changes := buildWebhookChanges("node", before, after)
	if _, ok := changes["priority"]; ok {
		t.Fatalf("after 里没有 priority 键，不该算清空：%+v", changes["priority"])
	}
	if _, ok := changes["assignee"]; ok {
		t.Fatalf("after 里没有经办人键，不该算移除")
	}
	if _, ok := changes["watchers"]; ok {
		t.Fatalf("after 里没有 watchers 键，不该算移除")
	}
	if _, ok := changes["status"]; !ok {
		t.Fatalf("两边都有的 status 应该被比出来")
	}
}

// 真清空要写"（空）"，不能以"→ "结尾；日期只留年月日；哈希类只说"有更新"。
func TestRenderWebhookChangeLinesEmptyDateTouched(t *testing.T) {
	before := map[string]any{"priority": "P2", "plannedStartAt": "2026-09-17T00:00:00Z", "contentVersionHash": "aaa"}
	after := map[string]any{"priority": "", "plannedStartAt": "2026-09-18T00:00:00Z", "contentVersionHash": "bbb"}
	lines := renderWebhookChangeLines(buildWebhookChanges("work_item", before, after))
	want := map[string]bool{"优先级：P2 → （空）": false, "计划开始：2026-09-17 → 2026-09-18": false, "内容：有更新": false}
	for _, line := range lines {
		if _, ok := want[line]; ok {
			want[line] = true
		}
	}
	for line, seen := range want {
		if !seen {
			t.Fatalf("缺少 %q，实际 %v", line, lines)
		}
	}
}

// 评论 / 关联关系 / 素材关联：没有前后快照，但要一句话说清发生了什么。
func TestWebhookAuxiliaryChangeLines(t *testing.T) {
	cases := []struct {
		event   string
		payload map[string]any
		want    string
	}{
		{"bug.comment_changed", map[string]any{"action": "deleted", "body": "API  自动化\n回复", "status": "deleted"}, "评论：删除「API 自动化 回复」"},
		{"requirement.comment_changed", map[string]any{"status": "active", "body": strings.Repeat("长", 50)}, "评论：新增「" + strings.Repeat("长", 40) + "…」"},
		{"requirement.relation_changed", map[string]any{"id": "a:b:replaces", "status": "active"}, "关联关系：已建立（替代）"},
		{"requirement.relation_changed", map[string]any{"relationType": "depends_on", "status": "deleted"}, "关联关系：已解除（依赖）"},
		{"requirement.material_link_changed", map[string]any{"status": "deleted"}, "素材关联：已解除"},
		{"bug.updated", map[string]any{"status": "handling"}, ""},
	}
	for _, c := range cases {
		lines := webhookAuxiliaryChangeLines(c.event, c.payload)
		got := strings.Join(lines, "|")
		if got != c.want {
			t.Fatalf("%s: got %q want %q", c.event, got, c.want)
		}
	}
}
