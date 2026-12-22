package caseimport

import (
	"strings"
	"testing"
)

// Multica 导出的用例集 MD：`#` 集合名、`##` 一级分组、`### 编号 标题` 用例、标题下 `- 键：值` 元信息
// （模块→二级分组、优先级→等级、用例类型→类型、其余→自定义字段）、`####` 小节（前置条件 / 测试步骤与预期结果 / 其余原文进自定义字段）。
func TestDetectMultica(t *testing.T) {
	kind, ok := Detect(readSample(t, "multica_soc.md"), "")
	if !ok || kind != KindMultica {
		t.Fatalf("Detect = %s/%v, 期望 %s", kind, ok, KindMultica)
	}
}

func TestParseMultica(t *testing.T) {
	set := mustParse(t, KindMultica, "multica_soc.md")
	if set.Name != "REQ-3882 / SOC-519 测试用例集" {
		t.Errorf("Set.Name = %q", set.Name)
	}
	if len(set.Groups) != 2 {
		t.Fatalf("一级分组数 = %d, 期望 2（## 一、/ ## 二、）", len(set.Groups))
	}
	g1 := set.Groups[0]
	if g1.Name != "一、原始源用例（60条）" {
		t.Errorf("Groups[0].Name = %q", g1.Name)
	}
	// 「模块」行 → 一级分组下的二级分组，同名复用；没有模块行的用例直接挂一级分组
	if len(g1.Children) != 1 || g1.Children[0].Name != "话题配置后台 / 聚合话题关联管理" {
		t.Fatalf("Groups[0].Children = %+v, 期望 1 个「话题配置后台 / 聚合话题关联管理」", names(g1.Children))
	}
	if n := len(g1.Children[0].Cases); n != 2 {
		t.Fatalf("模块分组用例数 = %d, 期望 2（TC-001、TC-002）", n)
	}
	if len(g1.Cases) != 1 || g1.Cases[0].ExternalID != "TC-003" {
		t.Fatalf("一级分组直挂用例 = %v, 期望只有 TC-003", ids(g1.Cases))
	}

	cases := collectCases(set.Groups)
	if len(cases) != 4 {
		t.Fatalf("总用例数 = %d, 期望 4", len(cases))
	}
	c := findCaseByID(cases, "TC-001")
	if c == nil {
		t.Fatal("缺少 TC-001")
	}
	if c.Title != "同一子话题关联到多个聚合话题" || c.Level != "P0" || c.TestType != "功能测试" {
		t.Errorf("TC-001 title=%q level=%q type=%q", c.Title, c.Level, c.TestType)
	}
	if !strings.HasPrefix(c.Precondition, "已登录 Social Admin 后台") {
		t.Errorf("TC-001 Precondition = %q", c.Precondition)
	}
	if len(c.Steps) != 3 {
		t.Fatalf("TC-001 步骤数 = %d, 期望 3", len(c.Steps))
	}
	if c.Steps[0].Step != "进入聚合话题「BTC上涨」编辑页，打开关联子话题弹层" {
		t.Errorf("TC-001 Steps[0].Step = %q", c.Steps[0].Step)
	}
	if c.Steps[0].Expected != "关联弹层：弹层打开，显示搜索框和子话题列表" {
		t.Errorf("TC-001 Steps[0].Expected = %q（预期括号里的场景名保留为前缀）", c.Steps[0].Expected)
	}
	if c.Incomplete {
		t.Errorf("TC-001 不应为草稿: %v", c.Warnings)
	}
	for key, want := range map[string]string{"场景": "子话题多聚合关联", "执行类型": "ui_flow", "自动化级别": "auto_semi", "需要登录": "是", "账号级别": "basic", "确认状态": "已确认"} {
		if got := c.CustomFields[key]; got != want {
			t.Errorf("TC-001 自定义字段 %s = %q, 期望 %q", key, got, want)
		}
	}
	if _, has := c.CustomFields["模块"]; has {
		t.Errorf("「模块」已用作分组，不应再进自定义字段")
	}
	for key, contains := range map[string]string{"测试数据": `"sub_topic"`, "需求与设计依据": "PRD §3.3", "涉及接口": "POST /admin/v1/topic/update", "接口契约": `"admin_update"`, "执行参考": `"navigation"`} {
		if got := c.CustomFields[key]; !strings.Contains(got, contains) {
			t.Errorf("TC-001 小节 %s 应原文保留并含 %q, 实得 %q", key, contains, got)
		}
	}
	if !strings.Contains(c.Raw, "#### 前置条件") || c.Line <= 0 || c.End <= c.Line {
		t.Errorf("TC-001 Raw/Line/End 异常: line=%d end=%d raw=%.30q", c.Line, c.End, c.Raw)
	}

	c2 := findCaseByID(cases, "TC-002")
	if c2 == nil || len(c2.Steps) != 2 {
		t.Fatalf("TC-002 缺失或步骤数不对: %+v", c2)
	}
	if want := "子话题「DOGE」：显示名称「DOGE」、浏览量「3000」\n子话题「BTC」：显示名称「BTC」、浏览量「2000」"; c2.Steps[1].Expected != want {
		t.Errorf("一步多条预期应按行合并, 实得 %q", c2.Steps[1].Expected)
	}
	if c2.Level != "P1" || c2.TestType != "边界测试" {
		t.Errorf("TC-002 level=%q type=%q", c2.Level, c2.TestType)
	}

	c3 := findCaseByID(cases, "TC-003")
	if c3 == nil || c3.Steps[0].Expected != "事情做成" {
		t.Fatalf("TC-003 不带场景名的「- 预期：」应原样取文本: %+v", c3)
	}

	add := findCaseByID(cases, "ADD-001")
	if add == nil {
		t.Fatal("缺少 ADD-001（ADD- 前缀的编号也是用例）")
	}
	if len(add.Steps) != 2 || add.Steps[1].Expected != "" || !add.Incomplete {
		t.Errorf("ADD-001 第 2 步缺预期应判草稿: steps=%+v incomplete=%v", add.Steps, add.Incomplete)
	}
	if set.Groups[1].Children[0].Name != "话题服务 / 聚合关系" {
		t.Errorf("Groups[1] 模块分组 = %v", names(set.Groups[1].Children))
	}
}

func names(groups []*Group) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		out = append(out, g.Name)
	}
	return out
}

func ids(cases []Case) []string {
	out := make([]string, 0, len(cases))
	for _, c := range cases {
		out = append(out, c.ExternalID)
	}
	return out
}
