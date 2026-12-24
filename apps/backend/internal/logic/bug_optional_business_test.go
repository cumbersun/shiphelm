package logic

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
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

// Backend Agent Bug 创建契约必须暴露 space_id 入参并传播到 BugLogic.Create，
// 否则业务线留空（F11）时空间归属无从传递，会被后端拒绝。
func TestAgentToolsExposeSpaceID(t *testing.T) {
	t.Run("struct_and_json_contract", func(t *testing.T) {
		field, ok := reflect.TypeOf(types.AgentBugCreateArguments{}).FieldByName("SpaceID")
		if !ok {
			t.Fatal("AgentBugCreateArguments 缺少 SpaceID 字段")
		}
		if tag := field.Tag.Get("json"); tag != "space_id,omitempty" {
			t.Fatalf("AgentBugCreateArguments.SpaceID json tag = %q, want %q", tag, "space_id,omitempty")
		}
		batchField, ok := reflect.TypeOf(types.AgentBugBatchCreateDefaults{}).FieldByName("SpaceID")
		if !ok {
			t.Fatal("AgentBugBatchCreateDefaults 缺少 SpaceID 字段")
		}
		if tag := batchField.Tag.Get("json"); tag != "space_id,omitempty" {
			t.Fatalf("AgentBugBatchCreateDefaults.SpaceID json tag = %q, want %q", tag, "space_id,omitempty")
		}

		encoded, err := json.Marshal(types.AgentBugCreateArguments{
			Title:       "留空业务线建单",
			Description: "通过 space_id 归属空间",
			SpaceID:     "space-1",
		})
		if err != nil {
			t.Fatalf("marshal AgentBugCreateArguments: %v", err)
		}
		var payload map[string]any
		if err := json.Unmarshal(encoded, &payload); err != nil {
			t.Fatalf("unmarshal marshaled payload: %v", err)
		}
		if payload["space_id"] != "space-1" {
			t.Fatalf("marshaled space_id = %#v, want %q", payload["space_id"], "space-1")
		}

		emptyEncoded, err := json.Marshal(types.AgentBugCreateArguments{
			Title:       "无显式空间",
			Description: "留空时 omitempty",
		})
		if err != nil {
			t.Fatalf("marshal empty SpaceID: %v", err)
		}
		if strings.Contains(string(emptyEncoded), `"space_id"`) {
			t.Fatalf("empty SpaceID should be omitted from JSON: %s", emptyEncoded)
		}
	})

	t.Run("strict_decode_and_request_propagation", func(t *testing.T) {
		args, err := decodeAgentBugCreateArguments(json.RawMessage(`{
			"title": "登录异常",
			"description": "业务线留空时携带 space_id 建单",
			"space_id": "  space-alpha  "
		}`))
		if err != nil {
			t.Fatalf("decode with space_id and omitted primary_business_id failed: %v", err)
		}
		if args.SpaceID != "space-alpha" {
			t.Fatalf("decoded SpaceID = %q, want %q", args.SpaceID, "space-alpha")
		}
		if args.PrimaryBusinessID != "" {
			t.Fatalf("omitted PrimaryBusinessID = %q, want empty", args.PrimaryBusinessID)
		}

		req := buildAgentBugCreateRequest(args, "")
		if req.SpaceId != "space-alpha" {
			t.Fatalf("CreateBugReq.SpaceId = %q, want %q", req.SpaceId, "space-alpha")
		}
		if req.PrimaryBusinessId != "" {
			t.Fatalf("CreateBugReq.PrimaryBusinessId = %q, want empty", req.PrimaryBusinessId)
		}

		if _, err := decodeAgentBugCreateArguments(json.RawMessage(`{
			"title": "登录异常",
			"description": "未知字段仍应被严格模式拒绝",
			"space_id": "space-alpha",
			"spaceId": "space-alpha"
		}`)); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("expected strict decode rejection for unknown field spaceId, got %v", err)
		}
	})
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
