package caseimport

import (
	"strings"
	"testing"
)

func TestParseCaseDesign(t *testing.T) {
	set := mustParse(t, KindCaseDesign, "case_design_ui.md")
	cases := collectCases(set.Groups)
	t.Logf("case_design 实测: 用例数=%d 根组数=%d", len(cases), len(set.Groups))

	if set.Name != "交易闪兑优化需求_机器人调试1019001 - 测试用例" {
		t.Errorf("Set.Name = %q", set.Name)
	}
	if len(cases) != 12 {
		t.Fatalf("总用例数 = %d, 期望 12", len(cases))
	}
	// 元信息块「测试用例文档信息」下无 TC 用例, 不建组。
	if findGroup(set.Groups, "测试用例文档信息") != nil {
		t.Error("不应保留「测试用例文档信息」元信息组")
	}
	if len(set.Groups) != 1 {
		t.Errorf("根组数 = %d, 期望 1", len(set.Groups))
	}
	mod := findGroup(set.Groups, "主标题文案替换（视觉图红框标注项）")
	if mod == nil {
		t.Fatal("缺少组「主标题文案替换（视觉图红框标注项）」")
	}
	if len(mod.Cases) != 5 {
		t.Errorf("该组用例数 = %d, 期望 5", len(mod.Cases))
	}

	c := findCaseByID(cases, "TC_M01_001")
	if c == nil {
		t.Fatal("缺少用例 TC_M01_001")
	}
	if c.Level != "P1" {
		t.Errorf("Level = %q, 期望 P1", c.Level)
	}
	if c.TestType != "正常流程" {
		t.Errorf("TestType = %q, 期望 正常流程(覆盖维度优先于标题前缀)", c.TestType)
	}
	if len(c.Steps) != 4 {
		t.Fatalf("Steps 长度 = %d, 期望 4", len(c.Steps))
	}
	if !strings.Contains(c.Steps[0].Step, "/zh/convert") {
		t.Errorf("Steps[0].Step = %q, 应含 /zh/convert", c.Steps[0].Step)
	}
	if c.Steps[0].Expected != "闪兑页首屏加载完成，页面左半部分出现宣传文案区" {
		t.Errorf("Steps[0].Expected 配对错误: %q", c.Steps[0].Expected)
	}
	if !strings.Contains(c.Steps[3].Expected, "GT闪兑") {
		t.Errorf("Steps[3].Expected = %q, 应含 GT闪兑", c.Steps[3].Expected)
	}
	if c.CustomFields["用例来源"] != "PRD方向性" {
		t.Errorf(`CustomFields["用例来源"] = %q, 期望 PRD方向性`, c.CustomFields["用例来源"])
	}
	if c.CustomFields["覆盖维度"] != "正常流程" {
		t.Errorf(`CustomFields["覆盖维度"] = %q, 期望 正常流程`, c.CustomFields["覆盖维度"])
	}
	if c.CustomFields["源TC"] != "TC-001" {
		t.Errorf(`CustomFields["源TC"] = %q, 期望 TC-001`, c.CustomFields["源TC"])
	}
	if strings.HasPrefix(c.Title, "[") {
		t.Errorf("Title 不应以 [ 开头: %q", c.Title)
	}
	if c.Title != "未登录打开闪兑页，左侧宣传区主标题显示 GT闪兑" {
		t.Errorf("Title = %q", c.Title)
	}
	if !strings.Contains(c.Precondition, "未登录") {
		t.Errorf("Precondition = %q", c.Precondition)
	}
	if c.TestObject != "UI" {
		t.Errorf("TestObject = %q, 期望 UI", c.TestObject)
	}
	if c.Incomplete {
		t.Errorf("TC_M01_001 不应为草稿态, Warnings=%v", c.Warnings)
	}

	// 样本内步骤与预期全部等量配对, 不应出现草稿用例。
	for _, cc := range cases {
		if cc.Incomplete {
			t.Errorf("用例 %s 不应为草稿态, Warnings=%v", cc.ExternalID, cc.Warnings)
		}
	}
}

// v3 导入回归：case_design 用「**测试步骤**/**预期结果**」加粗小节标题 + 编号列表
// （无冒号）引出步骤与预期，须正确解析为完整步骤，而非整节丢弃（steps=[] 被判待修正）。
func TestParseCaseDesignListStyleSteps(t *testing.T) {
	md := "# APIQ 导入集 X\n\n## 模块甲\n\n### 子模块\n\n" +
		"#### TC_IMP_X_001: [正常] 导入用例1\n" +
		"- **用例编号**: TC_IMP_X_001\n" +
		"- **优先级**: P1\n" +
		"- **前置条件**: 已登录\n\n" +
		"**测试步骤**\n1. 打开页面\n2. 点击按钮\n\n" +
		"**预期结果**\n1. 页面打开\n2. 弹窗出现\n"

	if kind, ok := Detect([]byte(md), ""); !ok || kind != KindCaseDesign {
		t.Fatalf("Detect = %v,%v, 期望 KindCaseDesign,true", kind, ok)
	}
	set, err := Parse(KindCaseDesign, []byte(md))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	cases := collectCases(set.Groups)
	c := findCaseByID(cases, "TC_IMP_X_001")
	if c == nil {
		t.Fatalf("缺少用例 TC_IMP_X_001，解析出 %d 条", len(cases))
	}
	if len(c.Steps) != 2 {
		t.Fatalf("Steps 长度 = %d, 期望 2（%+v）", len(c.Steps), c.Steps)
	}
	if c.Steps[0].Step != "打开页面" || c.Steps[0].Expected != "页面打开" ||
		c.Steps[1].Step != "点击按钮" || c.Steps[1].Expected != "弹窗出现" {
		t.Fatalf("步骤配对错误: %+v", c.Steps)
	}
	if c.Incomplete {
		t.Fatalf("完整用例不应判 Incomplete（warnings=%v）", c.Warnings)
	}
}
