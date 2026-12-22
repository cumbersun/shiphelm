package logic

import (
	"strings"
	"testing"
)

// 孤儿守卫（业务线与 space_id 不能同时为空）必须在**管道注入之后**执行。
//
// 2026-08-31 真机实测的失效形态，很值得记住：
//  1. 第一次调用被 agent-mcp 的确认门拦下，**根本没到后端**——守卫不会触发；
//  2. 用户点「确认」后带票重发，这次才真正进后端，被 decode 里的守卫拒掉；
//  3. 用户看到的是"确认了却建不出来"，而模型会自作聪明地补一个 space_id 再要一次确认。
//
// 这个位置错误是 44171827f 引入的：当时为修编译错误（decode 是纯函数拿不到 ctx）
// 把注入移到了调用方，守卫却留在 decode 里，于是守卫跑在注入之前。
// 而我此前的 E2E **只测到确认卡为止**，没走完落库，所以一直没暴露。
func TestBugBatchOrphanGuardRunsAfterPipeInjection(t *testing.T) {
	src := readLogicSource(t, "agent_mcp_bug_batch_logic.go")

	decodeAt := strings.Index(src, "func decodeAgentBugBatchCreateArguments")
	entryAt := strings.Index(src, "func (l *AgentMCPLogic) BatchCreateBugs")
	guardAt := strings.Index(src, `业务线留空时必须提供 batch_defaults.space_id`)
	injectAt := strings.Index(src, "ctxkey.GetCallerSpaceID(l.ctx)")
	for name, at := range map[string]int{"decode": decodeAt, "BatchCreateBugs": entryAt, "守卫": guardAt, "管道注入": injectAt} {
		if at < 0 {
			t.Fatalf("找不到 %s", name)
		}
	}
	if guardAt > decodeAt && guardAt < entryAt {
		t.Fatal("孤儿守卫又落回 decodeAgentBugBatchCreateArguments 里了。\n" +
			"decode 是纯函数拿不到 ctx，守卫会先于 P1a 的空间注入执行，" +
			"把本来能自动补上空间的正常调用误杀——且只在用户点确认后才暴露。")
	}
	if guardAt < injectAt {
		t.Fatal("孤儿守卫排在管道注入之前。\n" +
			"有页面上下文时空间是系统自动带上的；先判就等于要求模型自己传 space_id，" +
			"正是 P1a 要消灭的事。")
	}
	// 报错文案要告诉两类调用方各自该怎么办，否则模型只会瞎猜着补参数
	if !strings.Contains(src, "有页面上下文时系统会自动带上，无需你传") ||
		!strings.Contains(src, "codrive.space.list") {
		t.Error("守卫的报错没说清两类调用方各自怎么办（有/无页面上下文），" +
			"模型只能靠猜——实测它会自己补一个 space_id 再要一次确认。")
	}
}
