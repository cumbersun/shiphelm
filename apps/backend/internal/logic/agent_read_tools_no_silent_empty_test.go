package logic

import (
	"os"
	"strings"
	"testing"
)

// TestReadToolsNeverSilentlyEmptyOnBadSpaceID 锁死 P0 底线：
// **读工具收到一个查不到/无权的 space_id，绝不静默当作「没有数据」返回空列表。**
//
// 2026-08-30 真机实测的完整因果链：
//   模型把 space_id 第 4 位 c 写成 f（6c6c376f… → 6c6f376f…）
//   → codrive.business.list 返回 total:0
//   → 模型认定「该空间没有配置任何业务线和项目」
//   → 推导出「需要管理员执行占位项目初始化脚本 manual__t32…sql」
//   → 排查方向落到一个根本不存在的空间上，整轮 E2E 白跑
//
// 空结果和「你给的 ID 不对」是两件事。混在一起，调用方（模型或人）
// 只会在错误方向上越走越远。36 位 UUID 错一位肉眼几乎看不出来，必须由系统点名。
//
// 这条底线**不会被后续方案取代**：即使 P1 让 space_id 由管道注入、
// P2 换成短句柄，仍会有第三方调用、历史数据、人工调用传入无效 ID。
func TestReadToolsNeverSilentlyEmptyOnBadSpaceID(t *testing.T) {
	raw, err := os.ReadFile("agent_mcp_reference_list_logic.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	if !strings.Contains(src, "func errSpaceOutOfScope(") {
		t.Fatal("缺少统一的「space_id 超出授权范围」错误出口")
	}
	// 错误必须可行动：点名坏 ID + 指出可能抄错 + 列出有效 ID
	for _, want := range []string{"不在当前用户可访问的空间范围内", "抄错", "当前可用的空间 ID"} {
		if !strings.Contains(src, want) {
			t.Errorf("错误文案缺少 %q——它会被 Abee 原样转述给用户，含糊的报错会让模型自己编解决办法", want)
		}
	}

	// 三个读工具的「space_id 不在授权范围」分支都必须走这个出口，不得返回空列表
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		if !strings.Contains(line, "!containsAgentID(scope.SpaceIDs, spaceID)") {
			continue
		}
		// 看紧随其后的返回语句
		if i+1 >= len(lines) {
			continue
		}
		next := lines[i+1]
		if strings.Contains(next, "Response{") && strings.Contains(next, "[]types.Agent") {
			t.Errorf("第 %d 行：space_id 不在授权范围时仍返回空列表，没有报错。\n"+
				"现象：模型无法区分「这个空间没数据」和「你给的 ID 不存在」，"+
				"会沿着错误方向继续推导。\n实际: %s", i+2, strings.TrimSpace(next))
		}
		if !strings.Contains(next, "errSpaceOutOfScope") {
			t.Errorf("第 %d 行：应返回 errSpaceOutOfScope，实际: %s", i+2, strings.TrimSpace(next))
		}
	}
}

// TestGenuinelyEmptyStillReturnsEmpty 反向保护：真的没数据时必须正常返回空，不能一并改成报错。
// 「空间存在但没有模板」「用户没有任何可访问空间」都是合法的空结果。
func TestGenuinelyEmptyStillReturnsEmpty(t *testing.T) {
	raw, err := os.ReadFile("agent_mcp_reference_list_logic.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	for _, legit := range []string{
		"if len(spaces) == 0 {",                     // 空间存在但没模板
		"if hasScope && len(scope.SpaceIDs) == 0 {", // 用户无任何可访问空间
	} {
		if !strings.Contains(src, legit) {
			t.Errorf("合法的空结果分支被误删了：%s\n"+
				"P0 只针对「ID 查不到」，不能把真的没数据也改成报错。", legit)
		}
	}
}
