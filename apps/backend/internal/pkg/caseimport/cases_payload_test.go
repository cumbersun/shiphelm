package caseimport

import (
	"encoding/json"
	"strings"
	"testing"
)

// /cases 载荷：键名与结构对齐 qc-infra；本包 parseQcInfra 能把它读回来（往返）。

func TestCasesPayloadCaseDesign(t *testing.T) {
	text := string(readSample(t, "case_design_ui.md"))
	set := mustParse(t, KindCaseDesign, "case_design_ui.md")
	p := BuildCasesPayload(set, text, CasesPayloadInput{DocKey: "MM-x-ui-1", TaskName: "交易闪兑", DocVersion: 3})
	if p.Dialect != "ui" || p.RawEditOnly || p.SupportsTimeline || p.PageTitle != "用例审核" || p.DocKey != "MM-x-ui-1" || p.DocVersion != 3 || p.TaskName != "交易闪兑" || p.DocTitle != set.Name {
		t.Fatalf("bits = %+v", p)
	}
	if len(p.Modules) != 5 || p.Modules[0].ID != "mod-1" || p.Modules[0].ParentID != nil || len(p.Modules[0].Children) != 4 ||
		p.Modules[1].ID != "mod-2" || *p.Modules[1].ParentID != "mod-1" || p.Modules[0].Line != 7 {
		t.Fatalf("modules = %+v", p.Modules)
	}
	if len(p.Cases) != 12 {
		t.Fatalf("cases = %d", len(p.Cases))
	}
	c := p.Cases[0]
	if c.ID != "TC_M01_001" || c.Title != "[正常] 未登录打开闪兑页，左侧宣传区主标题显示 GT闪兑" || c.Raw != "" || c.Status != "untested" ||
		*c.ModuleID != "mod-2" || c.Module != "主标题文案替换（视觉图红框标注项）" {
		t.Fatalf("case 0 = %+v", c)
	}
	if c.Meta["用例编号"] != "TC_M01_001" || c.Meta["优先级"] != "P1" || c.Meta["优先级档"] != "P1" || c.Meta["用例来源"] != "PRD方向性" || c.Meta["覆盖维度"] != "正常流程" || c.Meta["前置条件"] == "" {
		t.Fatalf("meta = %v", c.Meta)
	}
	if !strings.Contains(c.Content, "- **前置条件**: ") || !strings.Contains(c.Content, "  | # | 操作 | 期望结果 | 步骤结果 |") ||
		!strings.Contains(c.Content, "  | 1 | 在未登录状态下打开闪兑页默认地址") || !strings.Contains(c.Content, "- **用例来源**: PRD方向性") {
		t.Fatalf("content = %s", c.Content)
	}
	if len(p.Sections) != 0 || len(p.DuplicateIDs) != 0 || p.CaseTemplates["case"] == "" || p.Capabilities[0] != "xmind" {
		t.Fatalf("sections/dup/templates = %v %v %v", p.Sections, p.DuplicateIDs, p.CaseTemplates)
	}
	// 往返：本包 qcinfra 解析器读回同样的用例与步骤。
	env, _ := json.Marshal(map[string]any{"data": p})
	back, err := Parse(KindQcInfra, env)
	if err != nil {
		t.Fatalf("round trip parse: %v", err)
	}
	cases := collectCases(back.Groups)
	if len(cases) != 12 || cases[0].ExternalID != "TC_M01_001" || len(cases[0].Steps) != 4 || cases[0].Steps[0].Expected != set.Groups[0].Children[0].Cases[0].Steps[0].Expected || cases[0].Level != "P1" {
		t.Fatalf("round trip cases = %d first = %+v", len(cases), cases[0])
	}
	if len(back.Groups) != 1 || len(back.Groups[0].Children) != 4 {
		t.Fatalf("round trip groups = %d", len(back.Groups))
	}
}

func TestCasesPayloadAacw(t *testing.T) {
	text := string(readSample(t, "aacw_api.md")) + "\n## 覆盖小结\n<!-- 结构大节 -->\n\n- 合计 6 条\n"
	set, err := Parse(KindAacw, []byte(text))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	p := BuildCasesPayload(set, text, CasesPayloadInput{DocKey: "MM-x-api-1", TaskName: "闪兑接口", DocVersion: 1})
	if p.Dialect != "api" || !p.RawEditOnly || p.PageTitle != "接口用例审核" || len(p.Filters) != 3 || p.CaseTemplates["scenario"] == "" {
		t.Fatalf("bits = %+v", p)
	}
	if len(p.Modules) != 4 || len(p.Cases) != 6 || len(p.Sections) != 1 || p.Sections[0].Title != "覆盖小结" || p.Sections[0].Level != 2 {
		t.Fatalf("modules %d cases %d sections %+v", len(p.Modules), len(p.Cases), p.Sections)
	}
	c := p.Cases[0]
	if c.ID != "TC_convert_user_0e0c_101" || c.Raw != c.Content || !strings.HasPrefix(c.Raw, "**类型**: 正向") ||
		c.Meta["类型"] != "正向" || c.Meta["优先级"] != "P0" || c.Meta["优先级档"] != "P0" || *c.ModuleID != "mod-2" || c.Module != "正向" {
		t.Fatalf("case 0 = %+v", c)
	}
	env, _ := json.Marshal(map[string]any{"data": p})
	back, err := Parse(KindQcInfra, env)
	if err != nil {
		t.Fatalf("round trip parse: %v", err)
	}
	cases := collectCases(back.Groups)
	orig := collectCases(set.Groups)
	if len(cases) != 6 || cases[0].ExternalID != orig[0].ExternalID || len(cases[0].Steps) != len(orig[0].Steps) || cases[0].Steps[1].Expected != orig[0].Steps[1].Expected {
		t.Fatalf("round trip = %+v", cases[0])
	}
}

func TestCasesPayloadHelpers(t *testing.T) {
	for in, want := range map[string]string{"p0": "P0", "P0（核心链路）": "P0", "PO 核心": "P0", "Ｐ１": "P1", "高危": "", "P9": ""} {
		if got := normalizePriority(in); got != want {
			t.Fatalf("normalizePriority(%q) = %q, want %q", in, got, want)
		}
	}
	body := "- 类型（仅正向）：正向\n```\n- 优先级：P9\n```\n**优先级**: P1"
	if extractField(body, "类型") != "正向" || extractField(body, "优先级") != "P1" || extractField(body, "无") != "" {
		t.Fatalf("extractField = %q %q", extractField(body, "类型"), extractField(body, "优先级"))
	}
	// 重复编号登记行号（1 起）。
	text := "# d\n\n## M01 m\n\n#### TC_M01_001: a\n**测试步骤**:\n1. x\n**预期结果**:\n1. y\n\n---\n\n#### TC_M01_001: b\n**测试步骤**:\n1. x\n**预期结果**:\n1. y\n"
	set, _ := Parse(KindCaseDesign, []byte(text))
	p := BuildCasesPayload(set, text, CasesPayloadInput{})
	if got := p.DuplicateIDs["TC_M01_001"]; len(got) != 2 || got[0] != 5 || got[1] != 13 {
		t.Fatalf("duplicateIds = %v", p.DuplicateIDs)
	}
}
