package logic

import (
	"os"
	"strings"
	"testing"
)

// TestRequirementBusinessOptionalAcrossLayers 锁死「需求侧业务线选填」在各层的口径一致。
//
// 背景：Bug 侧 F11 栽过一次——工具 schema 说必填、系统提示词说可选，模型在两者之间
// 反复试探，最后仍去追问用户。2026-08-30 需求侧实测复现了同一现象：
// 只给标题描述建需求，Abee 列出 16 条业务线要用户挑一条（Bug 侧此时已不再问）。
//
// 因此这里把**四层**一起断言，任何一层被改回必填都立刻红。
func TestRequirementBusinessOptionalAcrossLayers(t *testing.T) {
	read := func(t *testing.T, p string) string {
		t.Helper()
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", p, err)
		}
		return string(raw)
	}

	t.Run("单条工具schema必须是选填", func(t *testing.T) {
		src := read(t, "../../../../apps/agent-mcp/src/tools/save-requirement.tool.ts")
		if strings.Contains(src, "\n    business_id: stableId,\n") {
			t.Error("save-requirement 的 create schema 又把 business_id 设成必填了")
		}
		if !strings.Contains(src, "business_id: stableId.optional(),") {
			t.Error("save-requirement 的 create schema 缺少 business_id 选填声明")
		}
	})


	// 原「批量工具schema必须是选填」子测试钉的是 requirement-batch-create.tool.ts。
	// 2026-09-20 `codrive.requirement.batch_create` 已下架（81b6343ab），工具文件删除，
	// 该断言没有对象，删除。批量建需求改走 batch_grant + 逐条 save-requirement，
	// 下面单条工具那条就是它现在唯一的把关点。

	t.Run("describe不得再指示追问用户", func(t *testing.T) {
		for _, f := range []string{
			"../../../../apps/agent-mcp/src/tools/save-requirement.tool.ts",
			// requirement-batch-create.tool.ts 已随下架删除，见上。
		} {
			src := read(t, f)
			if strings.Contains(src, "put it into the single ask_user_input round") {
				t.Errorf("%s 的 business_id describe 仍在指示模型追问用户", f)
			}
			if !strings.Contains(src, "Optional — leave it out rather than asking") {
				t.Errorf("%s 的 business_id describe 缺少「不要追问、直接留空」的指示", f)
			}
		}
	})

	t.Run("单条建需求的后端校验不得把业务线列为必填", func(t *testing.T) {
		// 这一处漏了一整轮：F17 第一次只按文件名 grep 了 *requirement*，
		// 而单条建需求的校验在 agent_mcp_validation_logic.go（文件名不含 requirement）。
		// 真机实测才暴露，服务端返回 backend_validation: business_id is required。
		// 断言按**语义**盯住，不按文件名圈范围。
		src := read(t, "agent_mcp_validation_logic.go")
		if strings.Contains(src, `fmt.Errorf("%w: business_id is required"`) {
			t.Error("单条建需求的后端校验又把 business_id 设成必填了")
		}
	})

	t.Run("Go解码层不得把业务线列为必填", func(t *testing.T) {
		src := read(t, "agent_mcp_requirement_batch_logic.go")
		if strings.Contains(src, "batch_defaults.business_id is required") {
			t.Error("Go 解码层又把 batch_defaults.business_id 设成必填了。\n" +
				"现象：TS schema 说选填、模型照做省略，请求却在 Go 层被拒——Bug 侧 F11 同款坑。")
		}
	})

	t.Run("共同落库函数不得把主导业务线列为必填", func(t *testing.T) {
		// createRequirementInTx 是三条建需求路径的共同落库点：
		//   agent 单条（agent_mcp_requirement_logic.go）
		//   agent 批量（agent_mcp_requirement_batch_logic.go）
		//   手动表单
		// 这里必填 = 整个需求侧必填，前面几层放开全都没用。
		//
		// 这是 F17 漏掉的第三处。前两次没扫到的原因值得记住：
		//   1. 按文件名 grep *requirement*——校验却在 agent_mcp_validation_logic.go
		//   2. 按语义扫 business.*required 时**看到了**本文件，
		//      却判断成"属于 lifecycle API，不在 agent 链路上"。判断错了：
		//      lifecycle 正是 agent 的落库层。
		// 教训：不能靠"文件名/包名看起来像不像"排除，必须实际追调用链。
		src := read(t, "lifecycle_api_logic.go")
		if strings.Contains(src, `if resolvedLeadBusinessID == "" {`) {
			t.Error("createRequirementInTx 又把 leadBusinessId 设成必填了")
		}
		// 两道业务线权限校验必须只在有值时才做，否则等价于必填
		if !strings.Contains(src, `if resolvedLeadBusinessID != "" {`) {
			t.Error("业务线权限校验没有做判空保护——校验一个空值会退化成必填")
		}
	})

	t.Run("占位补全不得再回填业务线", func(t *testing.T) {
		src := read(t, "agent_mcp_requirement_batch_logic.go")
		if strings.Contains(src, "当前空间的「无归属」占位项目没有绑定业务线") {
			t.Error("占位补全又去取占位项目绑定的业务线了。\n" +
				"占位业务线已永久废除、占位项目也不再绑业务线，这段只会稳定抛错。")
		}
		// 项目侧的占位补全必须保留：requirements.project_id 是 NOT NULL
		if !strings.Contains(src, "placeholder.ProjectID") {
			t.Error("项目侧占位补全被误删——requirements.project_id 是 NOT NULL，缺了会直接写库失败")
		}
	})
}

// TestRequirementGuardJudgesEmptyBusiness 锁死 F19 的守卫判据。
//
// 旧判据是「业务线 == 占位业务线」。占位业务线已被删除，该判据**恒为 false**，
// 守卫等于失效——业务线为空的需求可以一路推进到上线，归属再也补不回来。
// 这是逐层清点才发现的，不是靠报错暴露的（它根本不报错）。
func TestRequirementGuardJudgesEmptyBusiness(t *testing.T) {
	raw, err := os.ReadFile("requirement_placeholder_guard.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	if strings.Contains(src, "isPlaceholderBusinessID(ctx, db") {
		t.Error("守卫仍在用「业务线是不是占位业务线」判定。\n" +
			"占位业务线已废除，这个判据恒为 false，守卫形同虚设。")
	}
	if !strings.Contains(src, `strings.TrimSpace(row.BusinessId.String) == "" &&`) {
		t.Error("守卫缺少「业务线为空」的新判据")
	}
	// 项目占位与业务线为空现在互相独立，不能再互相推断。
	// 注意断言的是**代码结构**而不是注释里的措辞——注释里会引用旧写法做说明，
	// 按散文匹配会误报（本条断言第一版就踩了这个）。
	for _, coupling := range []string{
		"status.BusinessIsUnresolved = true\n\t\treturn status, nil",
		"if status.ProjectIsPlaceholder {\n\t\tstatus.BusinessIsUnresolved = true",
	} {
		if strings.Contains(src, coupling) {
			t.Error("守卫仍保留「项目是占位 → 业务线必然也是占位」的耦合代码。\n" +
				"F18 之后占位项目不再绑业务线，这个前提不成立：\n" +
				"会把「项目占位但业务线已补全」误报成两个字段都缺，用户补完仍被拦。")
		}
	}
}
