package larkabee

import "testing"

func TestAgentJSONPayloadSingleIntroducedObject(t *testing.T) {
	body := `{"summary":"保留字符串中的 } 和 { 及转义\"","nested":{"ok":true}}`
	for _, raw := range []string{body, "```json\n" + body + "\n```", "已读取 Skill，以下是本轮 JSON：\n" + body, "已完成核验，结果如下：\n```json\n" + body + "\n```"} {
		if got := AgentJSONPayload(raw); got != body {
			t.Errorf("unique complete object not recovered: %q", got)
		}
	}
}

func TestAgentJSONPayloadDoesNotChooseBetweenResults(t *testing.T) {
	for _, raw := range []string{
		`先输出 {}，修正为 {"ok":true}`,
		`说明 {字段}，结果 {"ok":true}`,
		`[{"ok":true}]`,
		`先给数组 []，再给 {"ok":true}`,
		`结果 {"outer":{"ok":true}`,
		`结果 {"ok":true} 后面还有解释`,
		"说明\n```json\n{\"ok\":true}\n```\n更正为另一版",
	} {
		if got := AgentJSONPayload(raw); got != raw {
			t.Errorf("ambiguous or incomplete response was silently changed: %q => %q", raw, got)
		}
	}
}
