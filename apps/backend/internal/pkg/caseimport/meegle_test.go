package caseimport

import (
	"strings"
	"testing"
)

func TestParseMeegleTree(t *testing.T) {
	set := mustParse(t, KindMeegleTree, "meegle_tree.json")
	cases := collectCases(set.Groups)
	t.Logf("meegle_tree 实测: 拆分后用例数=%d 一级组数=%d", len(cases), len(set.Groups))

	if set.Name != "SP20✅【PreIPO交易】前端问题优化" {
		t.Errorf("Set.Name = %q", set.Name)
	}
	if len(cases) != 118 {
		t.Fatalf("拆分后总用例数 = %d, 期望 118", len(cases))
	}
	if len(set.Groups) != 19 {
		t.Fatalf("一级组数 = %d, 期望 19", len(set.Groups))
	}

	c := findCaseByID(cases, "ao44wk2z4wmu")
	if c == nil {
		t.Fatal("缺少 ExternalID=ao44wk2z4wmu 的用例")
	}
	if c.Title != "EN-FAQ保存时不自动添加反斜杠符号" {
		t.Errorf("Title = %q", c.Title)
	}
	if len(c.Steps) != 3 {
		t.Fatalf("Steps 长度 = %d, 期望 3", len(c.Steps))
	}
	for i, s := range c.Steps {
		if s.Expected == "" {
			t.Errorf("Steps[%d].Expected 为空", i)
		}
	}
	if c.CustomFields["meegle_set_id"] != "24821244" {
		t.Errorf(`CustomFields["meegle_set_id"] = %q, 期望 24821244`, c.CustomFields["meegle_set_id"])
	}
	if c.Level != "" || c.TestType != "" || c.TestObject != "" {
		t.Errorf("meegle 方言字段应留空: level=%q type=%q object=%q", c.Level, c.TestType, c.TestObject)
	}

	// 多前置拆分: ExternalID 形如 {用例id}:{前置id}, 第二条标题带「（2）」后缀。
	withColon := 0
	for _, cc := range cases {
		if strings.Contains(cc.ExternalID, ":") {
			withColon++
		}
	}
	if withColon == 0 {
		t.Fatal("应存在 ExternalID 含「:」的多前置拆分用例")
	}
	firstSplit := findCaseByID(cases, "75i8vefv1pon:r67df1tl6vhe")
	if firstSplit == nil {
		t.Fatal("缺少拆分用例 75i8vefv1pon:r67df1tl6vhe")
	}
	if firstSplit.Title != "同时3个及以下订单成交提示" {
		t.Errorf("拆分首条标题 = %q, 不应带后缀", firstSplit.Title)
	}
	secondSplit := findCaseByID(cases, "75i8vefv1pon:xcxov1vtxklx")
	if secondSplit == nil {
		t.Fatal("缺少拆分用例 75i8vefv1pon:xcxov1vtxklx")
	}
	if secondSplit.Title != "同时3个及以下订单成交提示（2）" {
		t.Errorf("拆分第二条标题 = %q, 期望带「（2）」后缀", secondSplit.Title)
	}
	if findCaseByID(cases, "75i8vefv1pon") != nil {
		t.Error("多前置用例节点不应再保留原始 id 的用例")
	}

	// 样本结构完整, 不应出现草稿用例。
	for _, cc := range cases {
		if cc.Incomplete {
			t.Errorf("用例 %s 不应为草稿态, Warnings=%v", cc.ExternalID, cc.Warnings)
		}
	}
}
