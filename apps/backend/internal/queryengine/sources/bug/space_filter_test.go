package bug

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
)

// findSpaceField 取出「空间隔离默认条件」字段。
func findSpaceField(t *testing.T) *queryengine.Field {
	t.Helper()
	for _, f := range DefaultFields {
		if f != nil && f.Key == "space_id" {
			return f
		}
	}
	t.Fatal("bug 数据源里找不到 space_id 默认条件字段")
	return nil
}

// TestSpaceFilterIsDualBranch 锁死 BUG 列表这条读路径的空间隔离语义。
//
// 背景（2026-08-30 真机实测）：BUG-2308~2311 落库完全正确——space_id 是对的、
// 业务线是空串、库里直查也查得到——但列表页搜标题返回「暂无 BUG」。
// 原因是本文件里的 space_id 条件当时只有「primary_business_id ∈ 该 space 下业务线」
// 这一半，业务线为空就永远匹配不上。
//
// 这是与 bugs_model.buildWhere **相互独立的第三条读路径**（列表的分组/排序/存为视图
// 走 queryengine）。审 bugs_model 时极易漏掉它，所以单独钉一条。
func TestSpaceFilterIsDualBranch(t *testing.T) {
	f := findSpaceField(t)
	resolved, err := f.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve 失败: %v", err)
	}
	expr := resolved.Expression

	// 左分支：新数据靠自己的 space_id 命中
	if !strings.Contains(expr, "b.space_id::text = s.sid") {
		t.Error("空间条件缺少「按 bugs.space_id 直接命中」的左分支。\n" +
			"现象：业务线为空的 Bug 落库正确却在列表里一条都查不到，接口返回「暂无 BUG」。")
	}
	// 右分支：存量 space_id 为 NULL 的老数据，可见性必须与改造前一致
	if !strings.Contains(expr, "b.space_id is null") || !strings.Contains(expr, "space_business") {
		t.Error("空间条件缺少「存量 space_id IS NULL 走业务线反推」的右分支，存量数据会集体失踪")
	}
}

// TestSpaceFilterHasExactlyOnePlaceholder 锁死占位符个数。
//
// buildDefaultFilterSQL（query_search_logic.go）对默认条件的占位符数量有硬限制：
// placeholderCount > 1 直接返回 error，整个 BUG 列表接口会失败。
// 写双分支时最自然的写法是把空间 ID 绑两次，正好会踩中这条，所以单独断言。
func TestSpaceFilterHasExactlyOnePlaceholder(t *testing.T) {
	f := findSpaceField(t)
	resolved, err := f.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve 失败: %v", err)
	}
	if n := strings.Count(resolved.Expression, "?"); n != 1 {
		t.Errorf("空间条件有 %d 个占位符，必须恰好 1 个。\n"+
			"buildDefaultFilterSQL 在 >1 时直接报错，BUG 列表接口会整个挂掉。\n"+
			"双分支要引用两次空间 ID 时，用 (select ?::text as sid) 先绑一次再引用。", n)
	}
}
