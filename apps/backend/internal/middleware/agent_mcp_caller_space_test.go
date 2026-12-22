package middleware

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// 管道空间的注入必须发生在**所有认证分支之前**。
//
// 本中间件有两条认证路径：`amcp_` 前缀的 Bearer 走 authenticateAgentAPICredential，
// cookie / 普通 Bearer 走 authenticateAgentPlatformSession。
// 最初只加在 API 凭据分支里——而 abee/limen 传的是用户平台会话 token，走的正是另一条，
// 于是整条产品链路上 P1a 管道注入压根不生效（2026-08-30 复盘发现，当时还误以为已生效）。
//
// 这条测试守的是"注入点在共享路径上"，而不是"代码里有这段"。
// 只断言存在的话，把它挪回任一分支内部依然会通过——那正是当初漏掉的形态。
func TestCallerSpaceInjectedBeforeAuthBranches(t *testing.T) {
	raw, err := os.ReadFile("agent_mcp_user_auth.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	inject := strings.Index(src, "ctxkey.CallerSpaceIDKey")
	if inject < 0 {
		t.Fatal("找不到管道空间注入——P1a 的整条链路依赖它")
	}
	if strings.Count(src, "ctxkey.CallerSpaceIDKey") != 1 {
		t.Fatalf("管道空间注入出现 %d 次，应当只有共享路径上的那一处；"+
			"每条认证分支各写一份，迟早会有分支被漏掉——这正是本次的 bug 形态",
			strings.Count(src, "ctxkey.CallerSpaceIDKey"))
	}

	for _, branch := range []string{
		"func authenticateAgentPlatformSession",
		"func authenticateAgentAPICredential",
	} {
		at := strings.Index(src, branch)
		if at < 0 {
			t.Fatalf("找不到认证分支 %s", branch)
		}
		if inject > at {
			t.Errorf("管道空间注入落在 %s 内部或其之后。\n"+
				"必须提到分支之前：两条分支对应两类调用方"+
				"（API 凭据=外部 MCP 客户端，平台会话=abee/limen 真实用户），\n"+
				"只覆盖其一等于该类调用方的空间注入完全失效。", branch)
		}
	}
}

// 注入只读请求头、不做鉴权判断，任何情况下都不得因为它而拒绝请求。
func TestCallerSpaceInjectionNeverRejects(t *testing.T) {
	raw, _ := os.ReadFile("agent_mcp_user_auth.go")
	src := string(raw)
	at := strings.Index(src, "X-Codrive-Space-Id")
	if at < 0 {
		t.Fatal("找不到 X-Codrive-Space-Id 读取处")
	}
	// 取注入语句所在的那个 if 块（到下一行 hookUserID 声明为止）
	end := strings.Index(src[at:], "hookUserID")
	if end < 0 {
		t.Fatal("定位注入块结尾失败")
	}
	block := src[at : at+end]
	for _, forbidden := range []string{"WriteError", "StatusForbidden", "StatusUnauthorized", "return"} {
		if strings.Contains(block, forbidden) {
			t.Errorf("注入块里出现了 %q。管道空间**不是权限来源**——"+
				"它只是省去模型抄 UUID，鉴权仍由下游与 authorized_space_ids 比对完成。\n"+
				"在这里拒绝请求会把一个便利特性变成新的故障点。", forbidden)
		}
	}
	_ = http.StatusOK
}
