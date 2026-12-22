package caseimport

import (
	"fmt"
	"strings"
	"testing"
)

// 编辑引擎（edit.go）：按样本文件做行级手术后重新解析，核对结构、编号与未触碰用例的原文不变。

func editApply(t *testing.T, kind Kind, sample string, ops []Op) (string, *EditResult, *Set) {
	t.Helper()
	text := string(readSample(t, sample))
	out, res, err := ApplyOps(kind, text, ops)
	if err != nil {
		t.Fatalf("ApplyOps: %v", err)
	}
	set, err := Parse(kind, []byte(out))
	if err != nil {
		t.Fatalf("reparse: %v", err)
	}
	return out, res, set
}

func rawByID(set *Set) map[string]string {
	out := map[string]string{}
	for _, c := range collectCases(set.Groups) {
		out[c.ExternalID] = c.Raw
	}
	return out
}

func idsOf(cases []Case) []string {
	out := make([]string, 0, len(cases))
	for _, c := range cases {
		out = append(out, c.ExternalID)
	}
	return out
}

func sameIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestWalkIDsMatchesGraphScheme(t *testing.T) {
	set := mustParse(t, KindCaseDesign, "case_design_ui.md")
	var groups, cases []string
	WalkIDs(set, func(id, parent string, g *Group) { groups = append(groups, id+"<"+parent) },
		func(id, groupID string, c *Case) { cases = append(cases, id+"@"+groupID+"="+c.ExternalID) })
	if groups[0] != "g1<" || groups[1] != "g1-1<g1" || len(groups) != 5 {
		t.Fatalf("groups = %v", groups)
	}
	if cases[0] != "g1-1-c1@g1-1=TC_M01_001" || cases[5] != "g1-2-c1@g1-2=TC_M01_006" {
		t.Fatalf("cases = %v", cases)
	}
	// 行号句柄：标题行就是样本里的那一行。
	if set.Groups[0].Line != 7 || set.Groups[0].Children[0].Cases[0].Line != 11 {
		t.Fatalf("lines: group %d case %d", set.Groups[0].Line, set.Groups[0].Children[0].Cases[0].Line)
	}
}

func TestEditNoOpsKeepsContent(t *testing.T) {
	for _, tc := range []struct {
		kind   Kind
		sample string
	}{{KindCaseDesign, "case_design_ui.md"}, {KindAacw, "aacw_api.md"}} {
		before := mustParse(t, tc.kind, tc.sample)
		_, res, after := editApply(t, tc.kind, tc.sample, nil)
		if len(res.Added) != 0 || len(res.Deleted) != 0 || len(res.Updated) != 0 {
			t.Fatalf("%s: empty ops produced result %+v", tc.kind, res)
		}
		b, a := rawByID(before), rawByID(after)
		if len(a) != len(b) {
			t.Fatalf("%s: case count %d → %d", tc.kind, len(b), len(a))
		}
		for id, raw := range b {
			if a[id] != raw {
				t.Fatalf("%s: raw of %s changed", tc.kind, id)
			}
		}
	}
}

func TestEditRenameGroup(t *testing.T) {
	before := mustParse(t, KindCaseDesign, "case_design_ui.md")
	out, _, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{{Op: "rename_group", GroupID: "g1-1", Name: "改名后的模块"}})
	if after.Groups[0].Children[0].Name != "改名后的模块" {
		t.Fatalf("group name = %q", after.Groups[0].Children[0].Name)
	}
	if !strings.Contains(out, "\n### 改名后的模块\n") {
		t.Fatal("heading line not rewritten in place")
	}
	if b, a := rawByID(before), rawByID(after); len(a) != len(b) || a["TC_M01_001"] != b["TC_M01_001"] {
		t.Fatal("cases changed by group rename")
	}
}

func TestEditAddGroupAndCase(t *testing.T) {
	_, res, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{
		{Op: "add_group", TempID: "tmpg-1", ParentID: "g1", Name: "新模块"},
		{Op: "add_case", TempID: "tmpc-1", GroupID: "tmpg-1", Title: "新用例"},
	})
	children := after.Groups[0].Children
	if len(children) != 5 || children[4].Name != "新模块" {
		t.Fatalf("children = %d last = %q", len(children), children[len(children)-1].Name)
	}
	if res.Added["tmpc-1"] != "TC_M01_013" || len(children[4].Cases) != 1 || children[4].Cases[0].ExternalID != "TC_M01_013" {
		t.Fatalf("added = %v cases = %v", res.Added, idsOf(children[4].Cases))
	}
	c := children[4].Cases[0]
	if c.Title != "新用例" || !c.Incomplete || !strings.Contains(c.Raw, "**用例编号**: TC_M01_013") || !strings.Contains(c.Raw, "**测试步骤**:") {
		t.Fatalf("new case = %+v", c)
	}
	if len(collectCases(after.Groups)) != 13 {
		t.Fatalf("case count = %d", len(collectCases(after.Groups)))
	}
}

func TestEditAddCaseAfterAnchor(t *testing.T) {
	_, res, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{
		{Op: "add_case", TempID: "tmpc-1", GroupID: "g1-1", AfterID: "g1-1-c2", Title: "插在 002 之后"},
	})
	got := idsOf(after.Groups[0].Children[0].Cases)
	want := []string{"TC_M01_001", "TC_M01_002", "TC_M01_013", "TC_M01_003", "TC_M01_004", "TC_M01_005"}
	if !sameIDs(got, want) || res.Added["tmpc-1"] != "TC_M01_013" {
		t.Fatalf("order = %v added = %v", got, res.Added)
	}
}

func TestEditAddCaseAacwFollowsNeighbourNumbering(t *testing.T) {
	_, res, after := editApply(t, KindAacw, "aacw_api.md", []Op{
		{Op: "add_case", TempID: "tmpc-1", GroupID: "g1-2", Title: "一致性新用例", Raw: "**类型**: 一致性\n**优先级**: P1\n**步骤**:\n1. 查\n**预期**:\n1. 对"},
	})
	got := idsOf(after.Groups[0].Children[1].Cases)
	if !sameIDs(got, []string{"TC_convert_user_0e0c_103", "TC_convert_user_0e0c_107"}) || res.Added["tmpc-1"] != "TC_convert_user_0e0c_107" {
		t.Fatalf("order = %v added = %v", got, res.Added)
	}
	c := after.Groups[0].Children[1].Cases[1]
	if c.Level != "P1" || len(c.Steps) != 1 || c.Steps[0].Expected != "对" || c.Incomplete {
		t.Fatalf("new aacw case = %+v", c)
	}
	// 接口前提块仍归接口组，未被新增挤走。
	if !strings.Contains(after.Groups[0].Description, "这是个什么接口") {
		t.Fatal("interface description lost")
	}
}

// 删用例后 B2 重排：M01 失去 003，其余按文档顺序压成 001..011（标题与正文编号行同步），正文其它内容不变。
func TestEditDeleteCaseCompactsNumbers(t *testing.T) {
	before := mustParse(t, KindCaseDesign, "case_design_ui.md")
	out, res, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{{Op: "delete_case", CaseID: "g1-1-c3"}})
	ids := idsOf(collectCases(after.Groups))
	want := make([]string, 0, 11)
	for i := 1; i <= 11; i++ {
		want = append(want, fmt.Sprintf("TC_M01_%03d", i))
	}
	if !sameIDs(ids, want) {
		t.Fatalf("ids after compaction = %v", ids)
	}
	if !sameIDs(res.Deleted, []string{"TC_M01_003"}) || len(res.Renamed) != 9 || res.Renamed["TC_M01_004"] != "TC_M01_003" || res.Renamed["TC_M01_012"] != "TC_M01_011" {
		t.Fatalf("deleted = %v renamed = %v", res.Deleted, res.Renamed)
	}
	if strings.Contains(out, "TC_M01_012") || strings.Contains(out, "TC_ZZTMP") {
		t.Fatal("old or temporary ids left in document")
	}
	// 改号只动编号本身：去掉编号后的原文逐字相同。
	b, a := rawByID(before), rawByID(after)
	for old, n := range res.Renamed {
		if strings.ReplaceAll(b[old], old, "") != strings.ReplaceAll(a[n], n, "") {
			t.Fatalf("raw of %s→%s changed beyond the id", old, n)
		}
	}
}

// 删一条 + 同模块新增：新增先得 max+1，B2 再把整个模块码压实，Added 回传终值；
// 文档顺序与编号顺序不一致时靠两段式临时号防撞。
func TestEditCompactionHandlesAddsAndUnorderedIDs(t *testing.T) {
	_, res, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{
		{Op: "delete_case", CaseID: "g1-1-c2"},
		{Op: "add_case", TempID: "tmpc-1", GroupID: "g1-1", Title: "补一条"},
	})
	if res.Added["tmpc-1"] != "TC_M01_005" || len(collectCases(after.Groups)) != 12 {
		t.Fatalf("added = %v count = %d", res.Added, len(collectCases(after.Groups)))
	}
	if !sameIDs(idsOf(after.Groups[0].Children[0].Cases), []string{"TC_M01_001", "TC_M01_002", "TC_M01_003", "TC_M01_004", "TC_M01_005"}) {
		t.Fatalf("first group = %v", idsOf(after.Groups[0].Children[0].Cases))
	}
	text := strings.Join([]string{
		"# 乱序", "", "## M01 模块", "",
		"#### TC_M01_003: 三", "**用例编号**: TC_M01_003", "**测试步骤**:", "1. a", "**预期结果**:", "1. b", "", "---", "",
		"#### TC_M01_001: 一", "**用例编号**: TC_M01_001", "**测试步骤**:", "1. a", "**预期结果**:", "1. b", "", "---", "",
		"#### TC_M01_004: 四", "**用例编号**: TC_M01_004", "**测试步骤**:", "1. a", "**预期结果**:", "1. b", "", "---", "",
		"#### TC_M01_002: 二", "**用例编号**: TC_M01_002", "**测试步骤**:", "1. a", "**预期结果**:", "1. b", "", "---", "",
	}, "\n")
	out, res2, err := ApplyOps(KindCaseDesign, text, []Op{{Op: "delete_case", CaseID: "g1-c4"}})
	if err != nil {
		t.Fatalf("ApplyOps: %v", err)
	}
	set, _ := Parse(KindCaseDesign, []byte(out))
	if !sameIDs(idsOf(set.Groups[0].Cases), []string{"TC_M01_001", "TC_M01_002", "TC_M01_003"}) {
		t.Fatalf("unordered compaction = %v", idsOf(set.Groups[0].Cases))
	}
	titles := []string{set.Groups[0].Cases[0].Title, set.Groups[0].Cases[1].Title, set.Groups[0].Cases[2].Title}
	if titles[0] != "三" || titles[1] != "一" || titles[2] != "四" {
		t.Fatalf("document order changed: %v", titles)
	}
	if res2.Renamed["TC_M01_003"] != "TC_M01_001" || res2.Renamed["TC_M01_001"] != "TC_M01_002" || res2.Renamed["TC_M01_004"] != "TC_M01_003" {
		t.Fatalf("renamed = %v", res2.Renamed)
	}
}

func TestEditMoveCase(t *testing.T) {
	_, res, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{
		{Op: "move_case", CaseID: "g1-1-c1", GroupID: "g1-3", AfterID: "g1-3-c2"},
	})
	ch := after.Groups[0].Children
	if !sameIDs(idsOf(ch[0].Cases), []string{"TC_M01_002", "TC_M01_003", "TC_M01_004", "TC_M01_005"}) {
		t.Fatalf("source group = %v", idsOf(ch[0].Cases))
	}
	if !sameIDs(idsOf(ch[2].Cases), []string{"TC_M01_008", "TC_M01_009", "TC_M01_001", "TC_M01_010"}) {
		t.Fatalf("target group = %v", idsOf(ch[2].Cases))
	}
	if !sameIDs(res.Updated, []string{"TC_M01_001"}) {
		t.Fatalf("updated = %v", res.Updated)
	}
	// 移到分组末尾（无锚点）落在该分组自身用例区末尾。
	_, _, after2 := editApply(t, KindAacw, "aacw_api.md", []Op{{Op: "move_case", CaseID: "g1-3-c1", GroupID: "g1-1"}})
	if !sameIDs(idsOf(after2.Groups[0].Children[0].Cases), []string{"TC_convert_user_0e0c_101", "TC_convert_user_0e0c_102", "TC_convert_user_0e0c_105", "TC_convert_user_0e0c_104"}) {
		t.Fatalf("aacw move = %v", idsOf(after2.Groups[0].Children[0].Cases))
	}
}

func TestEditRenameAndEditCase(t *testing.T) {
	before := mustParse(t, KindCaseDesign, "case_design_ui.md")
	raw := "**用例编号**: TC_M01_002\n**优先级**: P0\n**前置条件**: 已登录\n**测试步骤**:\n1. 打开页面\n\n**预期结果**:\n1. 显示 GT闪兑"
	out, res, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{
		{Op: "rename_case", CaseID: "g1-1-c1", Title: "改名后的标题"},
		{Op: "edit_case", CaseID: "g1-1-c2", Raw: raw},
	})
	cases := collectCases(after.Groups)
	c1 := findCaseByID(cases, "TC_M01_001")
	if c1 == nil || c1.Title != "改名后的标题" || c1.Raw != rawByID(before)["TC_M01_001"] {
		t.Fatalf("renamed case = %+v", c1)
	}
	c2 := findCaseByID(cases, "TC_M01_002")
	if c2 == nil || c2.Raw != raw || c2.Level != "P0" || len(c2.Steps) != 1 || c2.Steps[0].Expected != "显示 GT闪兑" {
		t.Fatalf("edited case = %+v", c2)
	}
	if strings.Count(out, "\n---\n") != strings.Count(string(readSample(t, "case_design_ui.md")), "\n---\n") {
		t.Fatal("separator count changed")
	}
	if !sameIDs(res.Updated, []string{"TC_M01_001", "TC_M01_002"}) {
		t.Fatalf("updated = %v", res.Updated)
	}
}

// 标题前缀保真：case_design 标题的「[正常]」类型前缀被解析进 TestType、不在 Title 里；
// 改标题 / 改正文 / 改号重渲标题行时，新标题不带前缀就把原前缀补回，不能因为编辑把类型标记丢掉。
func TestEditKeepsBracketPrefixOnTitle(t *testing.T) {
	doc := "# 文档\n\n## M01 模块\n\n#### TC_M01_001: [正常] 原标题\n**用例编号**: TC_M01_001\n**优先级**: P1\n\n---\n\n#### TC_M01_002: [异常] 第二条\n**用例编号**: TC_M01_002\n\n---\n\n## M02 模块二\n\n#### TC_M02_001: [正常] 第三条\n**用例编号**: TC_M02_001\n\n---\n"
	out, _, err := ApplyOps(KindCaseDesign, doc, []Op{
		{Op: "rename_case", CaseID: "g1-c1", Title: "新标题"},
		{Op: "edit_case", CaseID: "g1-c2", Title: "第二条改过", Raw: "**用例编号**: TC_M01_002\n**优先级**: P2"},
		{Op: "move_case", CaseID: "g2-c1", GroupID: "g1"},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	for _, want := range []string{"#### TC_M01_001: [正常] 新标题", "#### TC_M01_002: [异常] 第二条改过", "#### TC_M01_003: [正常] 第三条"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	// 新标题自带前缀时按新标题走，不重复补
	out2, _, err := ApplyOps(KindCaseDesign, doc, []Op{{Op: "rename_case", CaseID: "g1-c1", Title: "[异常] 改成异常"}})
	if err != nil || !strings.Contains(out2, "#### TC_M01_001: [异常] 改成异常") || strings.Contains(out2, "[正常] [异常]") {
		t.Fatalf("prefix in new title: err=%v out=\n%s", err, out2)
	}
}

func TestEditDeleteGroupCascade(t *testing.T) {
	_, res, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{{Op: "delete_group", GroupID: "g1-1"}})
	if len(after.Groups[0].Children) != 3 || len(collectCases(after.Groups)) != 7 || len(res.Deleted) != 5 {
		t.Fatalf("children %d cases %d deleted %v", len(after.Groups[0].Children), len(collectCases(after.Groups)), res.Deleted)
	}
}

func TestEditAacwTopLevelGroupSkipsTailSection(t *testing.T) {
	text := string(readSample(t, "aacw_api.md")) + "\n## 覆盖小结\n<!-- 结构大节 -->\n\n- 合计 6 条\n"
	out, _, err := ApplyOps(KindAacw, text, []Op{{Op: "add_group", TempID: "tmpg-1", Name: "POST /convert/order（下单）"}})
	if err != nil {
		t.Fatalf("ApplyOps: %v", err)
	}
	set, _ := Parse(KindAacw, []byte(out))
	if len(set.Groups) != 2 || set.Groups[1].Name != "POST /convert/order（下单）" {
		t.Fatalf("groups = %d", len(set.Groups))
	}
	if strings.Index(out, "## POST /convert/order") > strings.Index(out, "## 覆盖小结") {
		t.Fatal("new group landed after the tail section")
	}
}

func TestEditErrors(t *testing.T) {
	text := string(readSample(t, "case_design_ui.md"))
	for name, ops := range map[string][]Op{
		"unknown op":        {{Op: "renumber"}},
		"missing group":     {{Op: "rename_group", GroupID: "g9", Name: "x"}},
		"missing case":      {{Op: "delete_case", CaseID: "g1-1-c99"}},
		"third level group": {{Op: "add_group", TempID: "tmpg-1", ParentID: "g1-1", Name: "太深"}},
		"no temp id":        {{Op: "add_case", GroupID: "g1-1"}},
	} {
		if _, _, err := ApplyOps(KindCaseDesign, text, ops); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}
	if _, _, err := ApplyOps(KindSevenLevel, "# x", nil); err == nil {
		t.Fatal("seven_level should be rejected")
	}
}

// case_design 跨顶层模块移动按目标模块码改号（标题行 + 正文「用例编号」行），同模块内移动保号；aacw 一律保号。
func TestEditMoveCaseRenumbersAcrossTopModules(t *testing.T) {
	text := strings.Join([]string{
		"# 两个模块",
		"",
		"## M01 登录",
		"",
		"#### TC_M01_001: 登录成功",
		"**用例编号**: TC_M01_001",
		"**优先级**: P1",
		"**测试步骤**:",
		"1. 输入账号密码",
		"**预期结果**:",
		"1. 进入首页",
		"",
		"---",
		"",
		"#### TC_M01_002: 登录失败",
		"**用例编号**: TC_M01_002",
		"**测试步骤**:",
		"1. 输错密码",
		"**预期结果**:",
		"1. 提示错误",
		"",
		"---",
		"",
		"## M02 注册",
		"",
		"### 手机号注册",
		"",
		"#### TC_M02_001: 注册成功",
		"**用例编号**: TC_M02_001",
		"**测试步骤**:",
		"1. 填手机号",
		"**预期结果**:",
		"1. 注册成功",
		"",
		"---",
		"",
	}, "\n")
	out, res, err := ApplyOps(KindCaseDesign, text, []Op{{Op: "move_case", CaseID: "g1-c2", GroupID: "g2-1"}})
	if err != nil {
		t.Fatalf("ApplyOps: %v", err)
	}
	set, _ := Parse(KindCaseDesign, []byte(out))
	if !sameIDs(idsOf(set.Groups[0].Cases), []string{"TC_M01_001"}) {
		t.Fatalf("source = %v", idsOf(set.Groups[0].Cases))
	}
	target := set.Groups[1].Children[0]
	if !sameIDs(idsOf(target.Cases), []string{"TC_M02_001", "TC_M02_002"}) {
		t.Fatalf("target = %v", idsOf(target.Cases))
	}
	if res.Renamed["TC_M01_002"] != "TC_M02_002" || !sameIDs(res.Updated, []string{"TC_M02_002"}) {
		t.Fatalf("renamed = %v updated = %v", res.Renamed, res.Updated)
	}
	if !strings.Contains(out, "#### TC_M02_002: 登录失败\n**用例编号**: TC_M02_002\n") || strings.Contains(out, "TC_M01_002") {
		t.Fatalf("heading/field not renumbered:\n%s", out)
	}
	// 同顶层模块内移动保号；再次跨模块移动时按当前最大号递增。
	out2, res2, _ := ApplyOps(KindCaseDesign, out, []Op{
		{Op: "move_case", CaseID: "g2-1-c2", GroupID: "g1", AfterID: "g1-c1"},
	})
	if res2.Renamed["TC_M02_002"] != "TC_M01_002" || !strings.Contains(out2, "#### TC_M01_002: 登录失败") {
		t.Fatalf("move back renamed = %v", res2.Renamed)
	}
	_, res3, _ := editApply(t, KindAacw, "aacw_api.md", []Op{{Op: "move_case", CaseID: "g1-1-c1", GroupID: "g1-3"}})
	if len(res3.Renamed) != 0 {
		t.Fatalf("aacw must keep ids, renamed = %v", res3.Renamed)
	}
}

// 用例正文里的 1~4 级标题行会被解析成新的分组/用例、打乱整篇结构：add_case / edit_case 一律拒绝；标题里的换行换成空格，标题行保持一行。
func TestEditRejectsStructureLinesInBody(t *testing.T) {
	text := string(readSample(t, "case_design_ui.md"))
	for name, ops := range map[string][]Op{
		"edit_case case heading":  {{Op: "edit_case", CaseID: "g1-1-c2", Raw: "**优先级**: P0\n#### TC_M01_099: 注入用例"}},
		"edit_case group heading": {{Op: "edit_case", CaseID: "g1-1-c2", Raw: "正文\n## M09 注入模块"}},
		"edit_case top heading":   {{Op: "edit_case", CaseID: "g1-1-c2", Raw: "# 标题"}},
		"add_case heading":        {{Op: "add_case", TempID: "tmpc-1", GroupID: "g1-1", Title: "新", Raw: "### 子模块\n正文"}},
	} {
		_, _, err := ApplyOps(KindCaseDesign, text, ops)
		if err == nil || !strings.Contains(err.Error(), "1~4 级标题行") {
			t.Fatalf("%s: err = %v, want 标题行 rejection", name, err)
		}
	}
	// 5 级及以上标题、井号开头的普通文字是正文
	before := mustParse(t, KindCaseDesign, "case_design_ui.md")
	_, _, after := editApply(t, KindCaseDesign, "case_design_ui.md", []Op{
		{Op: "edit_case", CaseID: "g1-1-c2", Raw: "##### 小节\n#tag 不是标题\n正文"},
		{Op: "rename_case", CaseID: "g1-1-c1", Title: "第一行\n#### TC_M01_099: 注入"},
	})
	cases := collectCases(after.Groups)
	if len(cases) != len(collectCases(before.Groups)) {
		t.Fatalf("case count = %d, want %d", len(cases), len(collectCases(before.Groups)))
	}
	if c := findCaseByID(cases, "TC_M01_001"); c == nil || c.Title != "第一行 #### TC_M01_099: 注入" {
		t.Fatalf("title with newline = %+v, want single line", c)
	}
}
