package logic

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// F11 放开业务线必填后的三条纪律，靠源码断言守住。
// 用源码扫描而不是跑查询，是因为这几条一旦被改坏，症状都是"上线后才炸"：
// 写了 NULL 要等到有人建了无业务线的 Bug、且有人打开列表才暴露。
func TestBugOptionalBusinessInvariants(t *testing.T) {
	raw, err := os.ReadFile("bug_logic.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)

	// 这一处是 2026-08-30 真机 E2E 才暴露的漏网：审计时 grep 用的是 `PrimaryBusinessId`
	// （小写 d，types/model 的命名），而 agent 层字段叫 `PrimaryBusinessID`（大写 ID），
	// 精确匹配直接漏过——确认卡都出来了，却被服务端拦下。
	// 同一概念在不同层有不同命名风格时，必须按大小写不敏感重扫一遍。
	t.Run("agent层建Bug参数校验不得把业务线列为必填", func(t *testing.T) {
		raw, err := os.ReadFile("agent_mcp_bug_logic.go")
		if err != nil {
			t.Fatal(err)
		}
		agentSrc := string(raw)
		if strings.Contains(agentSrc, `arguments.DiscoveryPhase == "" || arguments.PrimaryBusinessID == ""`) {
			t.Error("agent 层又把 primary_business_id 加回必填列表。留空的兜底在 BugLogic.Create" +
				"（要求 space_id 可解析且可见性开关已开），不要在参数校验层重复拦截")
		}
		if strings.Contains(agentSrc, "primary_business_id are required") {
			t.Error("错误文案里仍把 primary_business_id 列为必填")
		}
	})

	t.Run("业务线不得重新变成必填", func(t *testing.T) {
		if strings.Contains(src, `return nil, fmt.Errorf("primaryBusinessId is required")`) {
			t.Error("业务线必填校验被改了回来。PD 拍板\"只给标题和描述就能建单\"，" +
				"若确需恢复必填，请同步改 AI 提示词、工具 schema 与前端表单，" +
				"否则模型会在\"提示词说可选、schema 说必填\"之间反复试探（T131 已踩过）")
		}
	})

	t.Run("空业务线不得走成权限错误", func(t *testing.T) {
		fn := extractFunc(src, "func (l *BugLogic) validateBusinessAuthorized")
		if fn == "" {
			t.Fatal("找不到 validateBusinessAuthorized")
		}
		if !strings.Contains(fn, `strings.TrimSpace(businessID) == ""`) {
			t.Error("validateBusinessAuthorized 缺少空值放行。缺了它，留空建单会报" +
				"\"您没有选择该业务线的权限\"——把人指向权限问题，真实原因却是没选业务线")
		}
	})

	t.Run("业务线留空时必须保证这条Bug看得见", func(t *testing.T) {
		if !strings.Contains(src, `if strings.TrimSpace(req.PrimaryBusinessId) == "" {`) {
			t.Fatal("缺少空业务线的防护分支")
		}
		// 条件一：推不出空间时不许建——否则任何空间的列表都查不到
		if !strings.Contains(src, "!spaceID.Valid") {
			t.Error("缺少空间归属检查。业务线和空间都为空时，这条 Bug 在任何列表里都查不到，" +
				"接口却返回成功——建完就找不着，比直接报错更难排查")
		}
		// 原本还有第二个条件"可见性开关必须已打开"。开关已于 2026-08-30 写死为 true
		// （理由见 bugSpaceFilterEnabled 注释），该分支不可达，已删除。
		// 这里反向断言：不得再把开关判断加回入口拦截，否则又会出现
		// "配置漏配 → 建单被拒 → 报错却指向业务线"的绕路排查。
		if strings.Contains(src, "!l.bugSpaceFilterEnabled()") {
			t.Error("入口处又出现开关判断。开关已写死为 true，不应再据它拦截建单")
		}
	})

	t.Run("可见性判定必须恒为真", func(t *testing.T) {
		fn := extractFunc(src, "func (l *BugLogic) bugSpaceFilterEnabled")
		if fn == "" {
			t.Fatal("找不到 bugSpaceFilterEnabled")
		}
		if strings.Contains(fn, "Config.BugSpaceFilter.Enabled") {
			t.Error("又改回读 Nacos 开关了。实测新旧语义在存量数据上等价（双向差集为 0），" +
				"留着开关只剩配置出错的风险：漏配或未重启都表现为'业务线留空建单被拒'，" +
				"而报错指向业务线，排查要绕一大圈")
		}
		if !strings.Contains(fn, "return true") {
			t.Error("bugSpaceFilterEnabled 应恒返回 true")
		}
	})

	t.Run("空业务线必须存空串，不得存 NULL", func(t *testing.T) {
		// model.Bugs.PrimaryBusinessId 是 string 不是 sql.NullString。
		// 实测：读到 NULL 会报 converting NULL to string is unsupported，
		// 且一行读失败会让整个列表查询失败——一条数据能让 BUG 列表页整个打不开。
		modelRaw, err := os.ReadFile("../model/bugs_model_gen.go")
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`PrimaryBusinessId\s+string\s+` + "`" + `db:"primary_business_id"` + "`").
			Match(modelRaw) {
			t.Error("PrimaryBusinessId 的类型被改了。若要改成 sql.NullString，" +
				"必须同时排查全部 35 处 model 实例读取点，并确认写入路径不会产生 NULL；" +
				"当前设计是\"空值存空串\"，消费侧全部按 TrimSpace != \"\" 判空，天然兼容")
		}
		// 写入路径不得出现把业务线置为 NULL 的写法
		if strings.Contains(src, "PrimaryBusinessId: sql.NullString{}") {
			t.Error("发现把业务线写成 NULL 的代码，会导致列表查询整体失败")
		}
	})
}

// AI 工具层必须真的暴露 space_id 入参，否则模型无从传递——
// 业务线留空时空间是唯一归属线索，拿不到就只能被后端拒绝，表现为"AI 建不了单"。
// 这个坑很隐蔽：后端 types 里 SpaceID 字段早就有（T129），工具 schema 却漏了，
// 而 schema 是 .strict()，模型即便自作主张传了也会被 zod 拒掉。
func TestAgentToolsExposeSpaceID(t *testing.T) {
	for _, tc := range []struct{ path, name string }{
		{"../../../agent-mcp/src/tools/save-bug.tool.ts", "单条建 Bug"},
		// batch-create-bugs.tool.ts 于 2026-09-20 随 codrive.bug.batch_create 一起下架
		// （81b6343ab）。批量建单现在就是逐条走 save-bug，所以这里只剩单条这一项，
		// 覆盖面没有减少。
	} {
		raw, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatalf("读取 %s 失败：%v", tc.path, err)
		}
		src := string(raw)
		if !strings.Contains(src, "space_id: stableId.optional()") {
			t.Errorf("%s 的 schema 缺少 space_id 入参。业务线选填后，"+
				"留空业务线的调用必须能带上空间，否则后端会拒绝创建", tc.name)
		}
		// 仅仅"文件里有 space_id"不够——它必须在**对外暴露**的那个 schema 对象里。
		// 2026-08-30 实测踩过：space_id 只加在内部校验用的 legacyCreateSchema，
		// 模型看到的 saveBugInput 里没有，于是 describe 要求传、schema 却不认，
		// .strict() 把它丢掉，后端永远收不到，表现为"业务线留空建单总被拒"，
		// 而报错指向"无法确定归属空间"，排查要绕过三层服务才能定位。
		if strings.Contains(tc.path, "save-bug") {
			i := strings.Index(src, "const saveBugInput = {")
			j := strings.Index(src, "const legacyCreateSchema")
			if i < 0 || j < 0 || i > j {
				t.Fatalf("%s 的 schema 结构变了，需重新确认哪个对象对外暴露", tc.name)
			}
			if !strings.Contains(src[i:j], "space_id:") {
				t.Errorf("%s 的 space_id 不在对外暴露的 saveBugInput 里（只加在内部 schema 无效）", tc.name)
			}
		}
		if !strings.Contains(src, "space.id") && !strings.Contains(src, "context envelope") {
			t.Errorf("%s 的 space_id describe 没说清从哪取值（会话上下文信封 space.id）", tc.name)
		}
	}
}

// extractFunc 取出以 sig 开头、到下一个顶层 func 之前的源码片段。
func extractFunc(src, sig string) string {
	i := strings.Index(src, sig)
	if i < 0 {
		return ""
	}
	rest := src[i+len(sig):]
	if j := strings.Index(rest, "\nfunc "); j >= 0 {
		return rest[:j]
	}
	return rest
}
