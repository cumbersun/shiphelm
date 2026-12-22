package caseimport

import (
	"strings"
	"testing"
)

func TestParseAacw(t *testing.T) {
	set := mustParse(t, KindAacw, "aacw_api.md")
	cases := collectCases(set.Groups)
	t.Logf("aacw 实测: 用例数=%d 根组数=%d", len(cases), len(set.Groups))

	if set.Name != "用例设计 · 交易闪兑优化需求-机器人调试1019002" {
		t.Errorf("Set.Name = %q", set.Name)
	}
	if len(cases) != 6 {
		t.Fatalf("总用例数 = %d, 期望 6", len(cases))
	}
	if len(set.Groups) != 1 {
		t.Fatalf("根组数 = %d, 期望 1", len(set.Groups))
	}
	iface := set.Groups[0]
	if !strings.Contains(iface.Name, "GET /convert/user/v1/balance") {
		t.Errorf("根组名 = %q, 应含 GET /convert/user/v1/balance", iface.Name)
	}
	if !strings.Contains(iface.Description, "这是个什么接口") {
		t.Errorf("根组 Description 应含「这是个什么接口」, 实得: %q", iface.Description)
	}
	// 正向/一致性/异常三个类型子组。
	if len(iface.Children) != 3 {
		t.Fatalf("类型子组数 = %d, 期望 3", len(iface.Children))
	}
	pos := findGroup(set.Groups, "正向")
	if pos == nil {
		t.Fatal("缺少子组「正向」")
	}
	if len(pos.Cases) != 3 {
		t.Errorf("「正向」组用例数 = %d, 期望 3", len(pos.Cases))
	}

	c := findCaseByID(cases, "TC_convert_user_0e0c_101")
	if c == nil {
		t.Fatal("缺少用例 TC_convert_user_0e0c_101")
	}
	if c.Level != "P0" {
		t.Errorf("Level = %q, 期望 P0", c.Level)
	}
	if c.TestType != "正向" {
		t.Errorf("TestType = %q, 期望 正向", c.TestType)
	}
	if len(c.Steps) != 3 {
		t.Fatalf("Steps 长度 = %d, 期望 3", len(c.Steps))
	}
	// 预期条目内的机器标记必须原样保留。
	if !strings.Contains(c.Steps[0].Expected, "<!-- A101-envelope -->") {
		t.Errorf("Steps[0].Expected 未保留机器标记: %q", c.Steps[0].Expected)
	}
	if c.CustomFields["值验证等级"] != "独立源比对" {
		t.Errorf(`CustomFields["值验证等级"] = %q, 期望 独立源比对`, c.CustomFields["值验证等级"])
	}
	if !strings.Contains(c.CustomFields["接口"], "GET /convert/user/v1/balance") {
		t.Errorf(`CustomFields["接口"] = %q, 应含接口组名`, c.CustomFields["接口"])
	}
	if c.TestObject != "API_HTTP" {
		t.Errorf("TestObject = %q, 期望 API_HTTP", c.TestObject)
	}
	if !strings.Contains(c.Precondition, "seo01") {
		t.Errorf("Precondition = %q", c.Precondition)
	}
	if c.Incomplete {
		t.Errorf("TC_..._101 不应为草稿态, Warnings=%v", c.Warnings)
	}

	// **类型** 字段优先于子组名默认值。
	c104 := findCaseByID(cases, "TC_convert_user_0e0c_104")
	if c104 == nil {
		t.Fatal("缺少用例 TC_convert_user_0e0c_104")
	}
	if c104.TestType != "业务异常" {
		t.Errorf("TC_..._104 TestType = %q, 期望 业务异常", c104.TestType)
	}
}
