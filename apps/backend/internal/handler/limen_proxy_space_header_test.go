package handler

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// TestLimenProxySanitizesSpaceHeader 锁死 P1a 在代理层的规范化。
//
// 代理默认原样透传请求头。当前空间头由前端提供（页面 URL 的 ?spaceId=），
// 属于**上下文提示**而非身份凭据——后端真正使用前仍会与 authorized_space_ids 比对，
// 伪造别人的空间 ID 只会换来「不在你可访问范围内」的报错，拿不到数据。
//
// 但仍要规范化：不加约束的话畸形值（换行、超长串、注入尝试）会一路带到 limen 再到
// agent-mcp。只放行合法 UUID，让下游只需处理「有合法值」或「没有值」两种情况。
func TestLimenProxySanitizesSpaceHeader(t *testing.T) {
	raw, err := os.ReadFile("limen_proxy_handler.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	if !strings.Contains(src, `r.Header.Get("X-Limen-Codrive-Space-Id")`) {
		t.Fatal("代理没有处理当前空间头——P1a 的链路会在这里断掉")
	}
	if !strings.Contains(src, "uuid.Parse(spaceID)") {
		t.Error("空间头没有做 UUID 形态校验，畸形值会一路透传到 limen 与 agent-mcp")
	}
	if !strings.Contains(src, `r.Header.Del("X-Limen-Codrive-Space-Id")`) {
		t.Error("非法值必须剥掉，不能原样放行——下游应只面对「合法值」或「无值」两种情况")
	}
	// 身份头仍必须是 Set 覆盖（不可伪造），这条不能因为新增空间头而被削弱
	for _, identity := range []string{`r.Header.Set("X-Gate-User-Id", userID)`, `r.Header.Set("X-Limen-Codrive-Token", token)`} {
		if !strings.Contains(src, identity) {
			t.Errorf("身份头覆盖被破坏：%s", identity)
		}
	}
}

// TestLimenProxyHeaderNamesAreStable 头名一旦改动，前端/limen 模板/agent-mcp 三处必须同步，
// 否则链路静默断开（limen 缺变量时只记 warning，不报错）。
func TestLimenProxyHeaderNamesAreStable(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/abee/limen/threads", nil)
	req.Header.Set("X-Limen-Codrive-Space-Id", "6c6c376f-d0c1-49e3-a708-64c7b11f43fc")
	if got := req.Header.Get("X-Limen-Codrive-Space-Id"); got == "" {
		t.Fatal("头名拼写错误")
	}
	// 提醒：改这个名字要同步三处——
	//   前端 api/limen/client.ts 的 headers.set
	//   limen 系统 MCP「调用上下文·参数模板」里的 ${x-limen-codrive-space-id}
	//   agent-mcp auth/platform-session-auth.service.ts 读 x-codrive-space-id（下游头名不同，勿混）
}

// 禁止用 uuid.NewString() 当 trace id。
//
// 这条是**文本守卫**，只管一件文本能管的事：别再把带横杠的 UUID 当 trace id 发出去。
// 带横杠的值到了 limen 会被抹掉横杠上报 Langfuse，同一个值于是有两种写法，
// 查的人得手动转换、还容易抄错（2026-09-28 就抄错过一次，查成 Trace not found）。
//
// 头有没有真的发出去、值对不对、是不是与 OTel 同源，一律不在这里用文本匹配判断——
// 那种守卫重构一下就假红、写在注释里就能骗过。真正的判据在
// limen_proxy_trace_test.go，它起一个假 limen 去看实际收到的头。
func TestLimenProxyDoesNotUseHyphenatedUUIDAsTraceID(t *testing.T) {
	raw, err := os.ReadFile("limen_proxy_handler.go")
	if err != nil {
		t.Fatalf("read handler: %v", err)
	}
	// 去掉注释行再匹配：注释里提到 uuid.NewString() 作为反例说明是合理的，
	// 不该因此判红（这个坑在 agent-mcp 那边踩过——注释里的字面量触发了守卫）。
	var code []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		code = append(code, line)
	}
	if strings.Contains(strings.Join(code, "\n"), "uuid.NewString()") {
		t.Fatal("不要用 uuid.NewString() 生成 trace id：带横杠，" +
			"limen 上报 Langfuse 时会抹掉横杠，同一个值变成两种写法")
	}
}
