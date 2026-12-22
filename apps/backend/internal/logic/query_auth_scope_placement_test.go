package logic

import (
	"os"
	"strings"
	"testing"
)

// TestAuthScopeFilterBranchesUseCorrectAlias 校验 buildAuthBusinessScopeFilter 里
// **每个 entity 分支只引用自己的表别名**。
//
// 为什么必须有这条：2026-08-30 我把「未分配业务线的 Bug 同空间可见」插错了分支——
// 落进了 case "requirement"，于是需求查询的 SQL 里出现了 b.primary_business_id，
// 而需求查询的别名是 r，根本没有 b 表。
// 后果：test 环境**所有非管理员用户的需求列表被打空**（管理员因跳过权限过滤而看不出异常，
// 我一开始就是被这一点误导的）。
//
// 更关键的是：当时的回归断言只检查了 `strings.Contains(src, "bb_unassigned")`——
// 「存在即通过」，插在哪个分支都算过。**弱断言比没有断言更危险**，它给了虚假的安全感。
// 这条测试改为校验"位置"，而不是"存在"。
func TestAuthScopeFilterBranchesUseCorrectAlias(t *testing.T) {
	raw, err := os.ReadFile("query_search_logic.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	fnStart := strings.Index(src, "func (l *SearchQueryLogic) buildAuthBusinessScopeFilter")
	if fnStart < 0 {
		t.Fatal("找不到 buildAuthBusinessScopeFilter")
	}
	fnEnd := strings.Index(src[fnStart+10:], "\nfunc ")
	if fnEnd < 0 {
		t.Fatal("定位函数结尾失败")
	}
	body := src[fnStart : fnStart+10+fnEnd]

	// 每个 entity 分支：允许的别名前缀，以及绝不允许出现的别名前缀
	branches := []struct {
		entity   string
		ownAlias string
		forbid   []string
	}{
		// 只禁"顶层引用别的实体主表"这一类。
		// 注意 bug 分支合法地在子查询里用 r（b.requirement_id IN (SELECT r.id FROM requirements r ...)），
		// 那是自带 FROM 的子查询，不算越界——所以 bug 分支不设禁项，避免误报。
		{`case "requirement":`, "r.", []string{"b.primary_business_id", "b.space_id"}},
		{`case "project":`, "p.", []string{"b.primary_business_id", "b.space_id"}},
		{`case "bug":`, "b.", nil},
		{`case "mission":`, "m.", []string{"b.primary_business_id", "b.space_id", "r.created_by"}},
	}
	for i, br := range branches {
		start := strings.Index(body, br.entity)
		if start < 0 {
			t.Fatalf("找不到分支 %s", br.entity)
		}
		end := len(body)
		if i+1 < len(branches) {
			if next := strings.Index(body, branches[i+1].entity); next > start {
				end = next
			}
		}
		segment := body[start:end]
		for _, bad := range br.forbid {
			if strings.Contains(segment, bad) {
				t.Errorf("%s 分支里出现了不属于它的别名/字段 %q。\n"+
					"该分支的查询别名是 %s——引用别的表会让 SQL 直接失败，\n"+
					"表现为该实体的列表对非管理员用户返回空（管理员跳过权限过滤，看不出异常）。",
					br.entity, bad, br.ownAlias)
			}
		}
	}

	// 「未分配业务线 → 同空间可见」必须落在 bug 分支内，不能只是"文件里存在"
	bugStart := strings.Index(body, `case "bug":`)
	if bugStart < 0 || !strings.Contains(body[bugStart:], "bb_unassigned") {
		t.Error("「未分配业务线 → 同空间可见」不在 buildAuthBusinessScopeFilter 的 bug 分支里。\n" +
			"注意：不能只断言文件里存在该关键字——那样插错分支也会通过。")
	}

	// bug 分支不设 forbid（子查询里合法地出现 r.），代价是"别名写错"抓不到：
	// 把 b.space_id 误写成 r.space_id 依然能通过上面的所有断言（2026-08-30 反向验证时
	// 实测到这个洞）。所以这里改用**正向断言**——顶层谓词必须逐字出现，
	// 用的是 bug 分支自己的别名 b.
	if bugStart >= 0 {
		bugSegment := body[bugStart:]
		required := []string{
			`COALESCE(b.primary_business_id, '') = ''`, // 主业务线为空
			`bb_unassigned.bug_id = b.id`,              // 无协作业务线
			`b.space_id IS NOT NULL`,                   // 有空间归属
			`b.space_id::text = ANY(?)`,                // 且落在授权空间内
		}
		for _, frag := range required {
			if !strings.Contains(bugSegment, frag) {
				t.Errorf("bug 分支缺少顶层谓词 %q。\n"+
					"这四段共同构成「未分配业务线 → 同空间可见」的完整限定，缺任意一段都会变味：\n"+
					"  少了前两段 = 已归属业务线的 Bug 也被放行（跨业务线越权）；\n"+
					"  少了后两段 = 未分配的 Bug 对全平台可见（跨空间泄漏，正是一期 P0）。\n"+
					"别名必须是 b.——bug 查询的主表别名是 b，写成 r./p. 会让 SQL 直接失败，\n"+
					"表现为非管理员用户的 BUG 列表被打空。", frag)
			}
		}
	}
}
