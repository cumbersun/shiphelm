package logic

import (
	"strings"
	"testing"
)

// 视图跑出来的每一行都必须能被认出是哪一行。
//
// 2026-09-10 在 test 上实测踩到：视图的 columns 是给 UI 用的可见列，里面从来没有
// id（页面自己另有行 key）。照搬 columns 做投影就把 id 一起滤掉了，于是模型跑完
// 「安全验收」视图拿到一堆行、23 列里一个标识都没有，对其中任何一条都做不了后续动作
// ——而"从晨会看板挑一条继续处理"正是这个工具的用途。
//
// 这个缺陷在返回体上看起来完全正常：没有报错、没有截断标记，只是少了一个键。
func TestAgentViewRowKeepsIdentityOutsideVisibleColumns(t *testing.T) {
	item := map[string]any{
		"id":             "6aa07478-490c-4679-b47c-e7d46e3a5582",
		"requirement_no": "REQ-2497",
		"title":          "MCP改名验证-可删",
		"priority":       "P1",
		"summary":        "不该出现，它不在可见列里",
	}
	// 真实视图的可见列长这样：有 title、有 priority，就是没有 id。
	columns := []string{"title", "priority", "tags"}

	row := shapeAgentViewRow(item, columns, nil)

	if row["id"] != "6aa07478-490c-4679-b47c-e7d46e3a5582" {
		t.Fatalf("行里没有 id，模型拿到这一行也没法对它做任何后续动作：%#v", row)
	}
	if row["requirement_no"] != "REQ-2497" {
		t.Fatalf("行里没有编号：%#v", row)
	}
	if row["title"] != "MCP改名验证-可删" || row["priority"] != "P1" {
		t.Fatalf("可见列丢了：%#v", row)
	}
	// 补标识不等于放弃投影：不在可见列、也不是标识的字段仍然不该出现。
	if _, leaked := row["summary"]; leaked {
		t.Fatalf("补标识把无关字段也带出来了，投影等于失效：%#v", row)
	}
}

// 截断路径与投影路径共用同一份标识名单——两处各写一份迟早漂。
func TestAgentViewTruncatedRowKeepsSameIdentityKeys(t *testing.T) {
	row := map[string]any{
		"id": "bug-1", "bug_no": "BUG-2793", "title": "标题",
		"blob": strings.Repeat("x", agentViewMaxRowBytes+1),
	}
	shrunk := truncateAgentViewRow(row, nil, nil)

	for _, key := range []string{"id", "bug_no", "title"} {
		if _, ok := shrunk[key]; !ok {
			t.Fatalf("截断后丢了标识字段 %s：%#v", key, shrunk)
		}
	}
	if shrunk["truncated"] != true {
		t.Fatalf("截断了却没打标，模型不知道这行是残缺的：%#v", shrunk)
	}
	if _, ok := shrunk["blob"]; ok {
		t.Fatalf("截断没起作用：%#v", shrunk)
	}
}

// 清空节点成员时返回体必须是 []，不能是 null。
//
// MCP 侧的写结果契约把 member_user_ids 声明成 z.array(id)，null 过不了它；
// 眼下靠宽松的结构化备选 schema 兜住，一旦以详细契约为准，一次成功的"清空成员"
// 就会被判成响应不匹配、回 DELIVERY_STATUS_UNKNOWN。2026-09-10 test 实测发现。
func TestAgentNonNilStringsNeverSerializesToNull(t *testing.T) {
	if got := agentNonNilStrings(nil); got == nil || len(got) != 0 {
		t.Fatalf("nil 切片没有被换成空数组：%#v", got)
	}
	// 已有内容原样保留，不要顺手复制一份或改顺序。
	original := []string{"user-1", "user-2"}
	got := agentNonNilStrings(original)
	if len(got) != 2 || got[0] != "user-1" || got[1] != "user-2" {
		t.Fatalf("非空切片被改动了：%#v", got)
	}
}
