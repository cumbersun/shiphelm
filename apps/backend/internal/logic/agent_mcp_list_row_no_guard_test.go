package logic

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// PRD §11 横切规则第 2 条：「id 必配名 / 编号，不许退回裸 id」。
//
// 2026-09-14 发版后发现这条规则只执行到了"关联对象"上（业务线、迭代、父需求…），
// **行自己的主 id 退回了裸 uuid**：work_item.search / workbench.query /
// requirement.context 的 work_items / context.search 四处都是。后果是子需求 A
// 的主要价值落空——模型从列表只能拿到 36 位 uuid，后续动作还得原样抄，
// 而"别让模型抄 36 位"正是加这套编号的初衷。
//
// 规则原文举的七个例子全是关联对象，没有一个是"这一行自己"，所以实现、验收
// 用了同一个偏窄的理解，互相印证不出问题。这组测试就是把"行自己也要有编号"
// 这半条钉在类型上：**新增列表行类型时，忘了加编号列会在这里直接红。**
func TestAgentListRowsCarryReadableNo(t *testing.T) {
	cases := []struct {
		name      string
		row       any
		idField   string
		noField   string
		noJSONTag string
	}{
		{"work_item.search 的行", types.AgentWorkItemSearchItem{}, "ID", "No", "no"},
		{"requirement.context 的 work_items", types.AgentWorkItemSummary{}, "ID", "No", "no"},
		{"workbench.query 看板行", types.AgentWorkbenchRow{}, "WorkItemID", "WorkItemNo", "work_item_no"},
		{"context.search 命中", types.ContextV2SearchHit{}, "ObjectID", "ObjectNo", "object_no"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			rowType := reflect.TypeOf(testCase.row)
			if _, ok := rowType.FieldByName(testCase.idField); !ok {
				t.Fatalf("%s 没有 id 字段 %s，用例本身过期了", rowType.Name(), testCase.idField)
			}
			field, ok := rowType.FieldByName(testCase.noField)
			if !ok {
				t.Fatalf("%s 缺少可读编号字段 %s —— 列表行只给裸 id，模型只能抄 36 位 uuid（PRD §11 规则 2）",
					rowType.Name(), testCase.noField)
			}
			tag := field.Tag.Get("json")
			if !strings.HasPrefix(tag, testCase.noJSONTag+",") && tag != testCase.noJSONTag {
				t.Fatalf("%s.%s 的 json tag 是 %q，期望 %q（键名变了模型就认不出来）",
					rowType.Name(), testCase.noField, tag, testCase.noJSONTag)
			}
		})
	}
}

// 编号为空时必须从 JSON 里消失，而不是给模型一个 "no": ""。
// 空串会让模型以为"这条真的没有编号"，进而把空串当参数传下去。
// 编号列允许为空是子需求 A 的兜底（技术方案 §3.4），所以"空"是正常状态，
// 不能因为它存在就退化成误导性的空字符串。
func TestAgentListRowNoOmittedWhenEmpty(t *testing.T) {
	for _, row := range []any{
		types.AgentWorkItemSearchItem{ID: "id-1"},
		types.AgentWorkItemSummary{ID: "id-1"},
		types.AgentWorkbenchRow{WorkItemID: "id-1"},
		types.ContextV2SearchHit{ObjectID: "id-1"},
	} {
		encoded, err := json.Marshal(row)
		if err != nil {
			t.Fatalf("序列化失败: %v", err)
		}
		for _, key := range []string{`"no":""`, `"work_item_no":""`, `"object_no":""`} {
			if strings.Contains(string(encoded), key) {
				t.Errorf("%T 空编号没有被省略，出现了 %s", row, key)
			}
		}
	}
}

// 有值时必须真的序列化出去——上一条只证明了"空的时候不出现"，
// 不加这条的话，一个永远为空的字段也能让上一条通过。
func TestAgentListRowNoSerializedWhenPresent(t *testing.T) {
	cases := []struct {
		row  any
		want string
	}{
		{types.AgentWorkItemSearchItem{ID: "id-1", No: "WI-35044"}, `"no":"WI-35044"`},
		{types.AgentWorkItemSummary{ID: "id-1", No: "WI-35044"}, `"no":"WI-35044"`},
		{types.AgentWorkbenchRow{WorkItemID: "id-1", WorkItemNo: "WI-35044"}, `"work_item_no":"WI-35044"`},
		{types.ContextV2SearchHit{ObjectID: "id-1", ObjectNo: "ART-2539"}, `"object_no":"ART-2539"`},
	}
	for _, testCase := range cases {
		encoded, err := json.Marshal(testCase.row)
		if err != nil {
			t.Fatalf("序列化失败: %v", err)
		}
		if !strings.Contains(string(encoded), testCase.want) {
			t.Errorf("%T 没有输出 %s，实际：%s", testCase.row, testCase.want, string(encoded))
		}
	}
}

// contextV2NoColumns 覆盖到的类型必须都在公开对象类型白名单里，
// 否则就是给一个永远不会命中的类型配了表名——纯粹的死配置。
func TestContextV2NoColumnsAreAllPublicTypes(t *testing.T) {
	for objectType := range contextV2NoColumns {
		if _, ok := contextV2PublicObjectTypes[objectType]; !ok {
			t.Errorf("contextV2NoColumns 里的 %q 不是公开对象类型，这条映射永远不会生效", objectType)
		}
	}
}
