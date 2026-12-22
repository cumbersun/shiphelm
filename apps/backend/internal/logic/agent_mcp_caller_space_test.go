package logic

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

func callerSpaceCtx(t *testing.T, piped string, authorizedSpaces []string, withScope bool) context.Context {
	t.Helper()
	ctx := context.Background()
	if piped != "" {
		ctx = context.WithValue(ctx, ctxkey.CallerSpaceIDKey, piped)
	}
	if withScope {
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
			"authorized_space_ids": authorizedSpaces,
		})
	}
	return ctx
}

// P1a 读路径的核心不变量：管道空间只能用来**收窄**，不能把原本查得到的结果变成空。
func TestPipedSpaceIDForRead(t *testing.T) {
	const inScope = "11111111-1111-1111-1111-111111111111"
	const outOfScope = "22222222-2222-2222-2222-222222222222"

	tests := []struct {
		name  string
		ctx   context.Context
		want  string
		guard string
	}{
		{"管道值在授权范围内则采用", callerSpaceCtx(t, inScope, []string{inScope}, true), inScope,
			"这是 P1a 的正常收窄路径，失效等于注入没生效"},
		{"管道值越权则退回原行为（不得静默返空）", callerSpaceCtx(t, outOfScope, []string{inScope}, true), "",
			"返回 outOfScope 会被塞进 WHERE，读工具静默返空——既违反 P0 也是回归"},
		{"没有 scope 视为不受限", callerSpaceCtx(t, inScope, nil, false), inScope,
			"管理员等未注入 scope 的调用不应被误伤"},
		{"scope 为空数组时不受限", callerSpaceCtx(t, inScope, []string{}, true), inScope,
			"空数组不等于'一个空间都不许访问'，语义与 hasScope=false 一致"},
		{"没有管道值时返回空", callerSpaceCtx(t, "", []string{inScope}, true), "",
			"前端未生效时必须保持注入前的行为"},
	}
	for _, test := range tests {
		if got := pipedSpaceIDForRead(test.ctx); got != test.want {
			t.Fatalf("%s: got %q want %q —— %s", test.name, got, test.want, test.guard)
		}
	}
}

// 读/写路径对"越权管道值"的处置必须相反，这个差异只存在于调用点的写法上，
// 很容易在后续改动中被顺手统一掉。这里把它钉死在源码位置上。
func TestCallerSpaceInjectionUsesRightHelperPerPath(t *testing.T) {
	// 写路径：必须用裸 ctxkey.GetCallerSpaceID（越权由各自的授权校验硬报错）
	writePaths := map[string]int{
		"agent_mcp_bug_logic.go":               1, // 单条建 bug
		"agent_mcp_bug_batch_logic.go":         1, // 批量建 bug
		"agent_mcp_requirement_logic.go":       1, // 单条建需求
		"agent_mcp_requirement_batch_logic.go": 1, // 批量建需求（resolveRequirementBatchSpaceID）
		"agent_mcp_project_logic.go":           1, // 建项目
		"bug_logic.go":                         1, // resolveBugSpaceID
	}
	// 读路径：必须用 pipedSpaceIDForRead（越权退回原行为，不得静默返空）
	readPaths := map[string]int{
		"agent_mcp_bug_search_space.go":       1,
		"agent_mcp_read_logic.go":             2, // 实体解析 + 找人
		"agent_mcp_project_list_logic.go":     1,
		"agent_mcp_requirement_list_logic.go": 1,
	}

	rawCall := regexp.MustCompile(`ctxkey\.GetCallerSpaceID\(l\.ctx\)`)
	guardedCall := regexp.MustCompile(`pipedSpaceIDForRead\(l\.ctx\)`)

	for file, want := range writePaths {
		src := readLogicSource(t, file)
		if got := len(rawCall.FindAllString(src, -1)); got != want {
			t.Fatalf("%s 写路径应有 %d 处 ctxkey.GetCallerSpaceID(l.ctx)，实际 %d 处", file, want, got)
		}
		if guardedCall.MatchString(src) {
			t.Fatalf("%s 是写路径，不能用 pipedSpaceIDForRead——越权时它会静默降级成"+
				"'当作没传 space_id'，于是写进默认空间，属于数据事故", file)
		}
	}
	for file, want := range readPaths {
		src := readLogicSource(t, file)
		if got := len(guardedCall.FindAllString(src, -1)); got != want {
			t.Fatalf("%s 读路径应有 %d 处 pipedSpaceIDForRead(l.ctx)，实际 %d 处", file, want, got)
		}
		if rawCall.MatchString(src) {
			t.Fatalf("%s 是读路径，不能用裸 ctxkey.GetCallerSpaceID——越权管道值会被塞进过滤条件，"+
				"结果静默返空（P0 违规 + 回归）", file)
		}
	}
}

// 实体解析的注入必须留在统一入口 ResolveEntities，不能退回到 resolveAgentSpaces：
// 后者对 req 的就地修改会顺带影响同一请求内的项目/业务线/人员解析，语义取决于执行顺序。
func TestEntityResolveInjectionStaysAtDispatcher(t *testing.T) {
	if strings.Contains(readLogicSource(t, "agent_mcp_entity_resolve_logic.go"), "CallerSpaceID") {
		t.Fatal("agent_mcp_entity_resolve_logic.go 不应再自行注入管道空间，" +
			"注入点在 agent_mcp_read_logic.go 的 ResolveEntities 入口")
	}
}

func readLogicSource(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", name, err)
	}
	return string(data)
}

// 三个 reference list 里，只有 template/business 该接管道，space.list 必须保持不接。
//
// space.list 是"我能访问哪些空间"的**发现入口**：第三方 MCP 客户端（codex / claude-code）
// 没有 page context，管道值为空，它们正是靠这个工具列出候选空间再选一个。
// 一旦给它接上管道，有 page context 时就只会返回当前空间——
// 「列出我能访问的空间」这个能力当场失效，而且失效得很安静（返回 1 条，看着像正常结果）。
func TestSpaceListMustNotBeNarrowedByPipe(t *testing.T) {
	src := readLogicSource(t, "agent_mcp_reference_list_logic.go")

	type fn struct {
		name   string
		wired  bool
		reason string
	}
	for _, f := range []fn{
		{"ListTemplates", true, "模板按空间划分，收窄是对的"},
		{"ListSpaces", false, "发现入口，收窄会堵死第三方 agent 选空间"},
		{"ListBusinesses", true, "业务线按空间划分，收窄是对的"},
	} {
		start := strings.Index(src, "func (l *AgentMCPLogic) "+f.name+"(")
		if start < 0 {
			t.Fatalf("找不到 %s", f.name)
		}
		end := strings.Index(src[start+10:], "\nfunc ")
		if end < 0 {
			end = len(src) - start - 10
		}
		body := src[start : start+10+end]
		got := strings.Contains(body, "pipedSpaceIDForRead(l.ctx)")
		if got != f.wired {
			verb := "不该接管道却接了"
			if f.wired {
				verb = "该接管道却没接"
			}
			t.Errorf("%s %s。理由：%s", f.name, verb, f.reason)
		}
	}
}
