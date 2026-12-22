package caseimport

import (
	"reflect"
	"strings"
	"testing"
)

// ai-test-kit（ATK）新版生成的原生产物 MD：`##` 模块、`###` 子模块或用例（`### TC-001 标题`）、
// `- **键**: 值` 字段行、「测试步骤」下的 `| # | 操作 | 期望结果 |` 表格。
// 样本 atk_native.md 是 2026-12-01 经 ATK 实际生成的一份（37 条详细用例 + 2 条主流程）。
func TestDetectAtk(t *testing.T) {
	kind, ok := Detect(readSample(t, "atk_native.md"), "")
	if !ok || kind != KindAtk {
		t.Fatalf("Detect = %s/%v, 期望 %s", kind, ok, KindAtk)
	}
}

func TestParseAtk(t *testing.T) {
	set := mustParse(t, KindAtk, "atk_native.md")
	if set.Name != "资金划转功能-导入格式样本测试用例" {
		t.Errorf("Set.Name = %q", set.Name)
	}
	if len(set.Warnings) != 0 {
		t.Errorf("不应有集合级告警: %v", set.Warnings)
	}

	// `##` 是一级分组；`###` 里不带编号的是子分组，带编号的是用例。
	var roots []string
	for _, g := range set.Groups {
		roots = append(roots, g.Name)
	}
	if want := []string{"主流程", "资金划转", "质量与可靠性专项"}; !reflect.DeepEqual(roots, want) {
		t.Fatalf("一级分组 = %v, 期望 %v", roots, want)
	}
	quality := findGroup(set.Groups, "质量与可靠性专项")
	var subs []string
	for _, g := range quality.Children {
		subs = append(subs, g.Name)
	}
	if want := []string{"性能", "安全", "产品合理性"}; !reflect.DeepEqual(subs, want) || len(quality.Cases) != 0 {
		t.Fatalf("「质量与可靠性专项」子分组 = %v（直属用例 %d 条）, 期望 %v 且无直属用例", subs, len(quality.Cases), want)
	}
	for name, want := range map[string]int{"主流程": 2, "资金划转": 24, "性能": 3, "安全": 5, "产品合理性": 5} {
		if g := findGroup(set.Groups, name); g == nil || len(g.Cases) != want {
			t.Errorf("分组「%s」用例数不对, 期望 %d, 实得 %+v", name, want, g)
		}
	}
	cases := collectCases(set.Groups)
	if len(cases) != 39 {
		t.Fatalf("总用例数 = %d, 期望 39", len(cases))
	}

	c := findCaseByID(cases, "TC-001")
	if c == nil {
		t.Fatal("缺少用例 TC-001")
	}
	if c.Title != "从资产总览页点击现货账户的「划转」按钮，验证划转页默认值" {
		t.Errorf("Title = %q", c.Title)
	}
	if c.Level != "P0" || c.TestType != "功能测试" || c.Precondition != "用户已登录；现货账户有 USDT 余额" {
		t.Errorf("Level/TestType/Precondition = %q/%q/%q", c.Level, c.TestType, c.Precondition)
	}
	// 步骤取自「测试步骤」表格；一格里用 <br> 分隔的多条期望还原成换行。
	wantSteps := []Step{
		{Step: "打开资产总览页", Expected: "显示现货账户和合约账户各一行"},
		{Step: "点击现货账户行右侧的「划转」按钮", Expected: "1. 页面：进入划转页\n2. 转出账户：默认为现货账户\n3. 币种：默认为 USDT"},
	}
	if !reflect.DeepEqual(c.Steps, wantSteps) {
		t.Errorf("Steps = %+v, 期望 %+v", c.Steps, wantSteps)
	}
	for key, want := range map[string]string{
		"测试场景": "划转入口与默认值", "test_type": "ui_flow", "auto_level": "auto_full", "来源": "需求 F1：划转入口",
		"test_data": `{"账户":"现货账户","默认币种":"USDT"}`,
	} {
		if c.CustomFields[key] != want {
			t.Errorf("CustomFields[%q] = %q, 期望 %q", key, c.CustomFields[key], want)
		}
	}
	// 已映射到用例属性的字段、与标题层级重复的「所属模块」、只起引出表格作用的「测试步骤」都不进自定义字段。
	for _, key := range []string{"所属模块", "优先级", "类型", "前置条件", "测试步骤"} {
		if _, ok := c.CustomFields[key]; ok {
			t.Errorf("CustomFields 不应包含 %q", key)
		}
	}
	if c.Incomplete || len(c.Warnings) != 0 {
		t.Errorf("TC-001 不应待补全: warnings=%v", c.Warnings)
	}
	if !strings.Contains(c.Raw, "| 1 | 打开资产总览页 |") {
		t.Errorf("Raw 应保留正文原文: %q", c.Raw)
	}

	// 主流程用例（MF-xxx）与详细用例同样导入。
	mf := findCaseByID(findGroup(set.Groups, "主流程").Cases, "MF-001")
	if mf == nil || mf.Title != "资金划转端到端流程" || len(mf.Steps) != 1 || mf.CustomFields["关联详细用例"] != "TC-011" {
		t.Errorf("MF-001 = %+v", mf)
	}

	// 样本里有 8 个步骤没写期望结果，所在的 7 条用例判为待补全，其余完整。
	var incomplete []string
	for _, cc := range cases {
		if cc.Incomplete {
			incomplete = append(incomplete, cc.ExternalID)
		}
	}
	if want := []string{"TC-007", "TC-008", "TC-010", "TC-020", "TC-021", "TC-029", "TC-037"}; !reflect.DeepEqual(incomplete, want) {
		t.Errorf("待补全用例 = %v, 期望 %v", incomplete, want)
	}
	if c7 := findCaseByID(cases, "TC-007"); c7 == nil || len(c7.Steps) != 3 || c7.Steps[1].Expected == "" || c7.Steps[2].Expected != "" {
		t.Errorf("TC-007 应有 3 步且只有第 3 步缺期望: %+v", c7)
	}
}

// 分组按标题级别嵌套，用例挂在它上方最近的分组下；出现在任何分组之前的用例丢弃并告警。
func TestParseAtkGroupingAndOrphans(t *testing.T) {
	body := "- **优先级**: P1\n- **测试步骤**:\n  | # | 操作 | 期望结果 |\n  |---|---|---|\n  | 1 | 做一件事 | 事情做成 |\n\n"
	md := "# 集合\n\n### TC-001 没有分组的用例\n" + body +
		"## 模块甲\n\n### 子模块\n\n### TC-002 子模块下的用例\n" + body +
		"## 模块乙\n\n### TC-003 直接挂在模块下的用例\n" + body
	if kind, ok := Detect([]byte(md), ""); !ok || kind != KindAtk {
		t.Fatalf("Detect = %s/%v, 期望 %s", kind, ok, KindAtk)
	}
	set, err := Parse(KindAtk, []byte(md))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(set.Warnings) != 1 || !strings.Contains(set.Warnings[0], "TC-001") {
		t.Fatalf("没有分组的用例应丢弃并告警: %v", set.Warnings)
	}
	if len(set.Groups) != 2 {
		t.Fatalf("一级分组数 = %d, 期望 2", len(set.Groups))
	}
	a, b := set.Groups[0], set.Groups[1]
	if a.Name != "模块甲" || len(a.Cases) != 0 || len(a.Children) != 1 || a.Children[0].Name != "子模块" ||
		len(a.Children[0].Cases) != 1 || a.Children[0].Cases[0].ExternalID != "TC-002" {
		t.Fatalf("模块甲 = %+v", a)
	}
	if b.Name != "模块乙" || len(b.Children) != 0 || len(b.Cases) != 1 || b.Cases[0].ExternalID != "TC-003" {
		t.Fatalf("模块乙 = %+v", b)
	}
	if c := b.Cases[0]; c.Level != "P1" || len(c.Steps) != 1 || c.Steps[0].Step != "做一件事" || c.Steps[0].Expected != "事情做成" || c.Incomplete {
		t.Fatalf("TC-003 = %+v", c)
	}
}
