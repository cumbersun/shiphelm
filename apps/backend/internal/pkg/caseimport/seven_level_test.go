package caseimport

import (
	"testing"
)

func TestParseSevenLevel(t *testing.T) {
	set := mustParse(t, KindSevenLevel, "seven_level.md")
	cases := collectCases(set.Groups)
	t.Logf("seven_level 实测: 拆分后用例数=%d 一级组数=%d", len(cases), len(set.Groups))

	if set.Name != "SP20✅【PreIPO交易】前端问题优化" {
		t.Errorf("Set.Name = %q", set.Name)
	}
	if len(cases) != 118 {
		t.Fatalf("拆分后总用例数 = %d, 期望 118", len(cases))
	}
	if len(set.Groups) != 19 {
		t.Fatalf("一级组数 = %d, 期望 19", len(set.Groups))
	}

	c := findCaseByTitle(cases, "EN-FAQ保存时不自动添加反斜杠符号")
	if c == nil {
		t.Fatal("缺少用例「EN-FAQ保存时不自动添加反斜杠符号」")
	}
	if len(c.Steps) < 2 {
		t.Fatalf("Steps 长度 = %d, 期望 ≥2", len(c.Steps))
	}
	for i, s := range c.Steps {
		if s.Expected == "" {
			t.Errorf("Steps[%d].Expected 为空", i)
		}
	}
	if c.Precondition != "用户在admin后台编辑PreIPO展示信息配置的EN-FAQ内容" {
		t.Errorf("Precondition = %q", c.Precondition)
	}
	// MD 无 id, Level/TestType/TestObject 留空。
	if c.ExternalID != "" || c.Level != "" || c.TestType != "" || c.TestObject != "" {
		t.Errorf("七级标题方言字段应留空: id=%q level=%q type=%q object=%q",
			c.ExternalID, c.Level, c.TestType, c.TestObject)
	}

	// 多前置拆分: 第一条不加后缀, 第二条加「（2）」。
	first := findCaseByTitle(cases, "同时3个及以下订单成交提示")
	if first == nil {
		t.Fatal("缺少拆分首条「同时3个及以下订单成交提示」")
	}
	if first.Precondition != "用户在PreIPO详情页且同时有2个订单成交" {
		t.Errorf("拆分首条 Precondition = %q", first.Precondition)
	}
	second := findCaseByTitle(cases, "同时3个及以下订单成交提示（2）")
	if second == nil {
		t.Fatal("缺少拆分第二条「同时3个及以下订单成交提示（2）」")
	}
	if second.Precondition != "用户在PreIPO详情页且同时有3个订单成交" {
		t.Errorf("拆分第二条 Precondition = %q", second.Precondition)
	}
	if len(second.Steps) != 1 {
		t.Errorf("拆分第二条 Steps 长度 = %d, 期望 1", len(second.Steps))
	}

	// 样本步骤与预期严格 1:1, 不应出现草稿用例。
	for _, cc := range cases {
		if cc.Incomplete {
			t.Errorf("用例 %q 不应为草稿态, Warnings=%v", cc.Title, cc.Warnings)
		}
	}
}
