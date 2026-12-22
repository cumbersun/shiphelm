package caseimport

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseQcInfraUI(t *testing.T) {
	set := mustParse(t, KindQcInfra, "qcinfra_ui_cases.json")
	cases := collectCases(set.Groups)
	t.Logf("qcinfra_ui 实测: 用例数=%d 根组数=%d", len(cases), len(set.Groups))

	if set.Name != "交易闪兑优化需求_机器人调试1019001 - 测试用例" {
		t.Errorf("Set.Name = %q", set.Name)
	}
	if len(cases) != 12 {
		t.Fatalf("总用例数 = %d, 期望 12", len(cases))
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
	if len(c.Steps) != 4 {
		t.Fatalf("Steps 长度 = %d, 期望 4(从表格解析)", len(c.Steps))
	}
	if !strings.Contains(c.Steps[3].Expected, "GT闪兑") {
		t.Errorf("Steps[3].Expected = %q, 应含 GT闪兑", c.Steps[3].Expected)
	}
	if !strings.Contains(c.Steps[0].Step, "/zh/convert") {
		t.Errorf("Steps[0].Step = %q, 应含 /zh/convert", c.Steps[0].Step)
	}
	if c.Level != "P1" {
		t.Errorf("Level = %q, 期望 P1", c.Level)
	}
	if c.Title != "未登录打开闪兑页，左侧宣传区主标题显示 GT闪兑" {
		t.Errorf("Title 应去掉 [xxx] 前缀, 实得 %q", c.Title)
	}
	if c.TestType != "正常流程" {
		t.Errorf("TestType = %q, 期望 正常流程", c.TestType)
	}
	if !strings.Contains(c.Precondition, "未登录") {
		t.Errorf("Precondition = %q", c.Precondition)
	}
	if c.TestObject != "UI" {
		t.Errorf("TestObject = %q, 期望 UI", c.TestObject)
	}
	if c.CustomFields["用例来源"] != "PRD方向性" {
		t.Errorf(`CustomFields["用例来源"] = %q, 期望 PRD方向性`, c.CustomFields["用例来源"])
	}
	if _, ok := c.CustomFields["用例编号"]; ok {
		t.Error(`CustomFields 不应包含「用例编号」`)
	}
	if c.Incomplete {
		t.Errorf("TC_M01_001 不应为草稿态, Warnings=%v", c.Warnings)
	}
}

func TestParseQcInfraAPI(t *testing.T) {
	set := mustParse(t, KindQcInfra, "qcinfra_api_cases.json")
	cases := collectCases(set.Groups)
	t.Logf("qcinfra_api 实测: 用例数=%d 根组数=%d", len(cases), len(set.Groups))

	if set.Name != "用例设计 · 交易闪兑优化需求-机器人调试1019002" {
		t.Errorf("Set.Name = %q", set.Name)
	}
	if len(cases) != 6 {
		t.Fatalf("总用例数 = %d, 期望 6", len(cases))
	}
	if len(set.Groups) != 1 || !strings.Contains(set.Groups[0].Name, "GET /convert/user/v1/balance") {
		t.Errorf("根组应为接口组, 实得 %d 个", len(set.Groups))
	}

	c := findCaseByID(cases, "TC_convert_user_0e0c_101")
	if c == nil {
		t.Fatal("缺少用例 TC_convert_user_0e0c_101")
	}
	if len(c.Steps) != 3 {
		t.Fatalf("Steps 长度 = %d, 期望 3", len(c.Steps))
	}
	// 预期必须保留机器标记。
	if !strings.Contains(c.Steps[0].Expected, "<!-- A101-") {
		t.Errorf("Steps[0].Expected 未保留机器标记: %q", c.Steps[0].Expected)
	}
	if c.TestObject != "API_HTTP" {
		t.Errorf("TestObject = %q, 期望 API_HTTP", c.TestObject)
	}
	if c.TestType != "正向" {
		t.Errorf("TestType = %q, 期望 正向", c.TestType)
	}
	if c.Level != "P0" {
		t.Errorf("Level = %q, 期望 P0", c.Level)
	}
	if c.CustomFields["优先级档"] != "P0" {
		t.Errorf(`CustomFields["优先级档"] = %q, 期望 P0`, c.CustomFields["优先级档"])
	}
}

// ai-test-kit 文档在 qc-infra 按 aacw（dialect=api）入库，正文却是 ATK 写法：前置条件、步骤表格与其余字段都在正文里，
// meta 只有类型 / 优先级。样本 qcinfra_atk_cases.json 是 atk_native.md 那份文档在用例库里的 /cases 载荷。
func TestParseQcInfraAtkDoc(t *testing.T) {
	set := mustParse(t, KindQcInfra, "qcinfra_atk_cases.json")
	if len(set.Warnings) != 0 {
		t.Errorf("不应有集合级告警: %v", set.Warnings)
	}
	cases := collectCases(set.Groups)
	if len(cases) != 39 {
		t.Fatalf("总用例数 = %d, 期望 39", len(cases))
	}
	if q := findGroup(set.Groups, "质量与可靠性专项"); q == nil || len(q.Children) != 3 {
		t.Fatalf("「质量与可靠性专项」应有 3 个子分组: %+v", q)
	}

	c := findCaseByID(cases, "TC-001")
	if c == nil {
		t.Fatal("缺少用例 TC-001")
	}
	if c.Level != "P0" || c.TestType != "功能测试" || c.Precondition != "用户已登录；现货账户有 USDT 余额" {
		t.Errorf("Level/TestType/Precondition = %q/%q/%q", c.Level, c.TestType, c.Precondition)
	}
	if len(c.Steps) != 2 || c.Steps[1].Expected != "1. 页面：进入划转页\n2. 转出账户：默认为现货账户\n3. 币种：默认为 USDT" {
		t.Errorf("Steps = %+v", c.Steps)
	}
	if c.CustomFields["测试场景"] != "划转入口与默认值" || c.CustomFields["test_type"] != "ui_flow" || c.CustomFields["优先级档"] != "P0" {
		t.Errorf("CustomFields = %v", c.CustomFields)
	}
	// 这类文档不是接口用例：不沿用 api 线的 API_HTTP。
	if c.TestObject != "" {
		t.Errorf("TestObject = %q, 期望空", c.TestObject)
	}
	if c.Incomplete {
		t.Errorf("TC-001 不应待补全: %v", c.Warnings)
	}

	// 与直接解析同一份文档的 md 结果一致：标题、等级、类型、前置条件、步骤逐条相同。
	md := collectCases(mustParse(t, KindAtk, "atk_native.md").Groups)
	if len(md) != len(cases) {
		t.Fatalf("md 解析出 %d 条, 链接通道 %d 条", len(md), len(cases))
	}
	for i := range md {
		got := findCaseByID(cases, md[i].ExternalID)
		if got == nil {
			t.Fatalf("链接通道缺少用例 %s", md[i].ExternalID)
		}
		if got.Title != md[i].Title || got.Level != md[i].Level || got.TestType != md[i].TestType ||
			got.Precondition != md[i].Precondition || !reflect.DeepEqual(got.Steps, md[i].Steps) || got.Incomplete != md[i].Incomplete {
			t.Errorf("用例 %s 与 md 解析结果不一致:\n链接 %+v\n md  %+v", md[i].ExternalID, *got, md[i])
		}
	}
}
