package logic

import (
	"encoding/json"
	"strings"
	"testing"
)

// 分组视图在页面上是「分组 → 行」两层；对模型摊平成行 + group_key。
// 与工作台看板同一条整形规则：UI 的渲染树不直接外泄。
func TestAgentViewRowFlattensGroupingIntoAKey(t *testing.T) {
	t.Parallel()
	item := map[string]any{
		"id": "req-1", "title": "需求 A", "status": "in_progress",
		"project": "GateCodrive", "current_visible_node": "方案设计",
		"内部字段": "不该出现",
	}
	row := shapeAgentViewRow(item, []string{"title", "status"}, []string{"project", "current_visible_node"})

	if row["group_key"] != "GateCodrive / 方案设计" {
		t.Fatalf("分组键错：%v", row["group_key"])
	}
	// 只留视图配置的可见列——视图里没勾的列不该被带出来。
	if _, leaked := row["内部字段"]; leaked {
		t.Fatalf("返回了视图没配的列：%v", row)
	}
	if row["title"] != "需求 A" || row["status"] != "in_progress" {
		t.Fatalf("可见列丢了：%v", row)
	}
}

// 视图没配可见列时给全量：这是视图自己的语义，不是这一层替它做减法。
func TestAgentViewRowKeepsEverythingWhenNoColumnsConfigured(t *testing.T) {
	t.Parallel()
	row := shapeAgentViewRow(map[string]any{"a": 1, "b": 2}, nil, nil)
	if len(row) != 2 {
		t.Fatalf("未配置可见列时应当全量返回：%v", row)
	}
	if _, hasGroupKey := row["group_key"]; hasGroupKey {
		t.Fatalf("没有分组时不该凭空加 group_key：%v", row)
	}
}

// 视图的列是人自己配的，一行里塞进需求正文完全可能——一次 50 行就能把上下文吃光。
// 超限的行截断并打标，但必须留下"这是哪一行"，模型才知道去哪读详情。
func TestAgentViewRowTruncatesOversizedRows(t *testing.T) {
	t.Parallel()
	item := map[string]any{
		"id":             "req-1",
		"requirement_no": "REQ-3774",
		"title":          "需求 A",
		"description":    strings.Repeat("正文", 2000),
	}
	row := shapeAgentViewRow(item, []string{"id", "requirement_no", "title", "description"}, nil)

	if row["truncated"] != true {
		t.Fatalf("超限的行必须打标：%v", row)
	}
	if row["id"] != "req-1" || row["requirement_no"] != "REQ-3774" || row["title"] != "需求 A" {
		t.Fatalf("截断后必须留下能认出这一行的标识：%v", row)
	}
	if _, kept := row["description"]; kept {
		t.Fatalf("超长字段不该保留：%v", row)
	}
	encoded, _ := json.Marshal(row)
	if len(encoded) > agentViewMaxRowBytes {
		t.Fatalf("截断后仍然超限：%d 字节", len(encoded))
	}
}

func TestAgentViewGroupKeysParsing(t *testing.T) {
	t.Parallel()
	keys := agentViewGroupKeys(json.RawMessage(`[{"key":"project"},{"key":" status "},{"key":""}]`))
	if len(keys) != 2 || keys[0] != "project" || keys[1] != "status" {
		t.Fatalf("分组键解析错：%v", keys)
	}
	// 存量视图里绝大多数是 []，坏数据也不该让整个视图跑不出来。
	if keys := agentViewGroupKeys(json.RawMessage(`[]`)); len(keys) != 0 {
		t.Fatalf("空分组应当返回空：%v", keys)
	}
	if keys := agentViewGroupKeys(json.RawMessage(`{"broken":true}`)); keys != nil {
		t.Fatalf("坏数据应当当成无分组：%v", keys)
	}
}
