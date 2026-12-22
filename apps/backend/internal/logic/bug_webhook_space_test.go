package logic

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
)

// TestResolveCanonicalBugSpaceForBugPrefersOwnSpaceID 锁死：Bug 自带 space_id 时，
// 空间解析必须直接用它，不再去需求/项目/业务线里推断。
//
// 这里刻意不配置任何 ctxSvc 依赖（传 nil）：如果哪天有人把这个短路去掉，
// 函数就会掉进推断分支并因为 service context is nil 报错，测试立刻红。
func TestResolveCanonicalBugSpaceForBugPrefersOwnSpaceID(t *testing.T) {
	const want = "6c6c376f-d0c1-49e3-a708-64c7b11f43fc"
	bug := &model.Bugs{
		SpaceId: sql.NullString{String: want, Valid: true},
		// 三个推断来源全空——正是"业务线可留空"之后的真实形态
		PrimaryBusinessId: "",
	}
	got, err := resolveCanonicalBugSpaceForBug(context.Background(), nil, bug)
	if err != nil {
		t.Fatalf("Bug 自带 space_id 时不应报错，却得到: %v", err)
	}
	if got != want {
		t.Errorf("space_id = %q, want %q", got, want)
	}
}

// TestWebhookBugSpaceTakesExplicitSpaceID 锁死 webhook 事件发布这条路径。
//
// 为什么单独锁：Bug 创建校验通过、数据也能落库，错误却发生在**发 webhook 事件**时，
// 报文是 "resolve bug space: bug has no resolvable ownership field"——
// 文案里没有任何 webhook 字样，排查方向会被带到创建校验上。
// 这条断言确保 explicitSpaceID 形参还在，且排在推断之前。
func TestWebhookBugSpaceTakesExplicitSpaceID(t *testing.T) {
	raw, err := os.ReadFile("webhook_event_publish.go")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	src := string(raw)

	if !strings.Contains(src, "func spaceContextForWebhookBug(ctxSvc *svc.ServiceContext, explicitSpaceID, projectID, requirementID, primaryBusinessID string)") {
		t.Error("spaceContextForWebhookBug 丢了 explicitSpaceID 形参——Bug 自己的 space_id 又用不上了")
	}

	// 每一处调用都必须把 bug.SpaceId 传进去，漏一处就是漏一条事件路径
	callSites := strings.Count(src, "spaceContextForWebhookBug(ctxSvc,")
	withSpace := strings.Count(src, "spaceContextForWebhookBug(ctxSvc, nullableStringOrEmpty(bug.SpaceId),")
	if callSites != withSpace {
		t.Errorf("spaceContextForWebhookBug 有 %d 处调用，只有 %d 处传了 bug.SpaceId；"+
			"漏传的那条路径会在业务线留空时报 no resolvable ownership field", callSites, withSpace)
	}
	if withSpace == 0 {
		t.Error("一处都没传 bug.SpaceId")
	}
}
