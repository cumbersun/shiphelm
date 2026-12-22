package logic

import (
	"os"
	"strings"
	"testing"
)

// F13：分类字段的兜底值来自 enum_configs.is_default，不写死在代码里。
// 用源码断言守住三条纪律——这些一旦被改坏，症状都是"上线后才发现"：
// 模型留空却建单失败，或者兜底值悄悄变成了硬编码，运营改配置不再生效。
func TestBugEnumDefaultInvariants(t *testing.T) {
	raw, err := os.ReadFile("agent_mcp_bug_logic.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)

	t.Run("分类字段不得重新变成必填", func(t *testing.T) {
		if strings.Contains(src, `arguments.BugType == "" || arguments.DiscoveryMethod == ""`) {
			t.Error("分类字段被改回必填了。F13 起留空由 enum_configs 的 is_default 兜底，" +
				"必填会让兜底永远用不上，模型又得为填满字段去猜或追问用户")
		}
	})

	t.Run("兜底必须发生在枚举校验之前", func(t *testing.T) {
		iFill := strings.Index(src, "l.applyAgentBugEnumDefaults(&arguments)")
		iCheck := strings.Index(src, "l.validateAgentBugCreateEnumValues(arguments)")
		if iFill < 0 || iCheck < 0 {
			t.Fatal("找不到兜底或校验的调用点")
		}
		if iFill > iCheck {
			t.Error("兜底排在了校验之后。校验只认 active 集合内的值，空值过不去，" +
				"顺序反了兜底就永远不会生效")
		}
	})

	t.Run("兜底值不得硬编码", func(t *testing.T) {
		fn := extractFunc(src, "func (l *AgentMCPLogic) applyAgentBugEnumDefaults")
		if fn == "" {
			t.Fatal("找不到 applyAgentBugEnumDefaults")
		}
		for _, hardcoded := range []string{`"functional"`, `"qc_test"`, `"fe"`, `"test"`} {
			if strings.Contains(fn, hardcoded) {
				t.Errorf("兜底值 %s 被硬编码进代码了。它应当只来自 enum_configs.is_default——"+
					"放数据库里运营才能自行调整，不必改代码发版", hardcoded)
			}
		}
		if !strings.Contains(fn, "row.IsDefault") {
			t.Error("没有读取 is_default 标记")
		}
	})

	t.Run("没配默认值时不得挑一个凑数", func(t *testing.T) {
		fn := extractFunc(src, "func (l *AgentMCPLogic) applyAgentBugEnumDefaults")
		// 必须显式跳过非默认项，而不是取返回集合的第一条
		if !strings.Contains(fn, "!row.IsDefault") {
			t.Error("缺少'跳过非默认项'的判断。挑第一个凑数会把'配置缺失'悄悄变成'值填错了'，" +
				"错误指向完全跑偏")
		}
	})
}
