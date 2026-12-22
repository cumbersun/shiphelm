package logic

import (
	"strings"
	"testing"
)

// F13 闭环：批量建 Bug 的分类字段留空时，必须由服务端取 is_default 补齐，
// 而不是报 "<field> is required"。
//
// 为什么这条必须有：这些字段**语义上有默认值**（system_prompt 让模型
// 「推不出就取 is_default=true 的那项」），**契约上却曾是必填**——两件事不能并存。
// 模型读到有默认值就省略，工具拒收，于是每次批量建 Bug 都先撞一次 VALIDATION_FAILED
// 再重试。2026-08-31 真机连测四轮才定位：先补参数说明、再补 is_default 数据、
// 再把 is_default 透出给模型，都只让模型省略得更彻底，因为矛盾在契约本身。
//
// 这条守的是源码形态而非运行时——运行时要连库取枚举，单测里构造成本远高于收益，
// 而这几处一旦被改回去，症状是"批量建单每次多一轮往返"，不报错、不影响结果，
// 极难在日常使用中被发现。
func TestBugBatchEnumFallsBackToConfiguredDefault(t *testing.T) {
	src := readLogicSource(t, "agent_mcp_bug_batch_logic.go")

	if !strings.Contains(src, "defaultByField[row.FieldKey] = row.ItemKey") {
		t.Fatal("没有收集各字段的 is_default 兜底值——留空时无从补齐")
	}
	if !strings.Contains(src, "if fallback, ok := defaultByField[configKey]; ok {") {
		t.Fatal("checkEnum 留空分支没有先取兜底值。\n" +
			"直接报 required 会让模型每次批量建单都先失败一次——它按 system_prompt 的规矩省略了这些字段。")
	}
	// 没配兜底值时仍应报错，且错误信息要说清是"没配默认值"，不能只说 required
	if !strings.Contains(src, "is required and no default is configured for it") {
		t.Error("没配兜底值时的报错没说清原因。\n" +
			"只说 'x is required' 会把「该字段确实必填」和「运营忘了配默认值」混为一谈，" +
			"排查时看不出是数据问题还是契约问题。")
	}

	// 补齐后的值必须写回行，否则校验通过但落库仍是空
	for _, field := range []string{
		"merged[i].Severity = v",
		"merged[i].BugType = v",
		"merged[i].DiscoveryMethod = v",
		"merged[i].DiscoveryPhase = v",
		"merged[i].ClientTypes = []string{v}",
	} {
		if !strings.Contains(src, field) {
			t.Errorf("补齐后的值没有写回：缺 %q。\n"+
				"校验时用了兜底值、落库时仍是空，比直接报错更糟——数据默默不对。", field)
		}
	}
}

// 原 TestBugBatchRowEnumsAreOptionalInToolSchema 钉的是 agent-mcp 侧
// batch-create-bugs.tool.ts 的 zod 必须放开分类字段。
// 2026-09-20 `codrive.bug.batch_create` 已下架（81b6343ab），该工具文件随之删除，
// 这条断言没有了对象，删除。批量建单改走
// `codrive.bug.batch_grant` 发批次票 → 主 agent 逐条 `codrive.bug.save`，
// 而 save-bug.tool.ts 的分类字段选填由 bug_optional_business_test.go 里的
// TestAgentToolsExposeSpaceID 等用例继续钉住。
//
// 上面那条 TestBugBatchEnumFallsBackToConfiguredDefault 读的是后端
// agent_mcp_bug_batch_logic.go，文件仍在、用例仍绿，故保留不动。
