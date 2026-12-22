package logic

import (
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// system_prompt 明确要求模型「分类字段推不出来时，取 codrive.enum.list 返回里
// is_default=true 的那项」。这条规则要成立，前提是**工具真的把这个标志返回给模型**。
//
// 2026-08-31 真机实测：F13 做了库列、写了数据、model 层也读了，
// 唯独 AgentEnumItem 没有这个字段——返回给模型的 item 只有 item_key/cn_value/en_value。
// 规则在工具层无法执行，模型找不到默认项就**整个字段不填**，
// 批量建 Bug 的 severity 每次都要先撞一次 VALIDATION_FAILED 再重试
// （另外四个分类字段没暴露这个问题，是因为它们能从描述里推断出来；
//
//	严重级别从"渲染异常"这类文字里推不出等级，只能靠默认值——正好卡在唯一依赖它的字段上）。
func TestAgentEnumItemExposesIsDefault(t *testing.T) {
	raw, err := json.Marshal(types.AgentEnumItem{
		ItemKey: "major", CnValue: "主要 P2", EnValue: "Major", IsDefault: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	if !strings.Contains(got, `"is_default":true`) {
		t.Fatalf("codrive.enum.list 的 item 没有把 is_default 返回给模型：%s\n"+
			"system_prompt 让模型「取 is_default=true 的那项」，拿不到这个标志规则就是空转——"+
			"模型会放弃填该字段，触发 VALIDATION_FAILED 后多跑一轮往返。", got)
	}
	// 字段名必须与提示词里写的完全一致，改名等于让规则失效且不报错
	for _, k := range []string{`"item_key"`, `"is_default"`} {
		if !strings.Contains(got, k) {
			t.Errorf("缺少约定字段 %s：%s", k, got)
		}
	}
}

// 组装处必须真的把 model 层的值带上，而不是只在类型上留个字段。
func TestAgentEnumLogicPassesIsDefaultThrough(t *testing.T) {
	src := readLogicSource(t, "agent_mcp_enum_logic.go")
	if !strings.Contains(src, "IsDefault: row.IsDefault") {
		t.Fatal("agent_mcp_enum_logic.go 组装 AgentEnumItem 时没带上 IsDefault。\n" +
			"类型上有字段、组装时不赋值，返回的永远是 false——" +
			"比没有这个字段更隐蔽：模型会认为'所有项都不是默认项'。")
	}
}
