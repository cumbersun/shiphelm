package logic

import (
	"os"
	"strings"
	"testing"
)

// TestBugCreatePathHasNoPlaceholderFallback 锁死：建 Bug 的两条路径（单条 / 批量）都不再
// 调用占位业务线补全。
//
// 为什么值得单独写一条测试：这个坑在真机 E2E 上极难定位。
// 代码、镜像、limen 同步三层查下来全是对的，模型传参也完全正确（space_id 有、
// primary_business_id 正确地没有），但服务端稳定返回失败，错误文案是
// "当前空间还没有启用「无归属」默认项目，批量建需求无法省略项目和业务线，
//  请管理员执行 scripts/sql/manual__t32_requirement_placeholder_owner.sql"——
// 一条**建需求**的占位错误，出现在**建 Bug** 的链路上，把排查方向指向了完全错误的地方。
// 最后是从 Langfuse trace 里读服务端原始返回才定位到的。
//
// 一旦有人为了"业务线留空要有个兜底值"把这类补全加回来，这条测试立刻红。
func TestBugCreatePathHasNoPlaceholderFallback(t *testing.T) {
	for _, f := range []string{
		"agent_mcp_bug_logic.go",
		"agent_mcp_bug_batch_logic.go",
	} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", f, err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			code := strings.TrimSpace(line)
			// 只看真实代码，注释里保留说明是刻意的
			if strings.HasPrefix(code, "//") {
				continue
			}
			if strings.Contains(code, "applyAgentBugCreateBusinessDefault") ||
				strings.Contains(code, "resolvePlaceholderOwnership") ||
				strings.Contains(code, "errPlaceholderNotPreparedForSpace") {
				t.Errorf("%s 又出现了占位业务线兜底：%s\n"+
					"建 Bug 的业务线可以真的为空，空间归属由 bugs.space_id 决定，不需要占位顶位。", f, code)
			}
		}
	}
}

// TestBugCreateHelperRemoved 锁死函数本体已删除（只留说明注释）。
// 留着一个没人调用的私有函数，下次很容易被"看着像是漏调了"重新接回去。
func TestBugCreateHelperRemoved(t *testing.T) {
	raw, err := os.ReadFile("agent_mcp_requirement_batch_logic.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if strings.Contains(string(raw), "func (l *AgentMCPLogic) applyAgentBugCreateBusinessDefault(") {
		t.Error("applyAgentBugCreateBusinessDefault 函数体又出现了，应保持删除状态")
	}
	// 需求侧占位机制必须还在：占位项目是按空间隔离的，和被清理的全局占位业务线不是一回事
	if !strings.Contains(string(raw), "applyAgentRequirementCreateDefaults") {
		t.Error("建需求侧的占位补全被误删了——需求侧改造是批次二 F17-F21 的范围，不应在此顺手动")
	}
}
