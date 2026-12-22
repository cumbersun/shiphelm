package logic

import (
	"os"
	"strings"
	"testing"
)

// TestBugSpaceIDUsedAtEveryLayer 是一次性把「业务线可留空」这件事在各层的落点全部钉住。
//
// 背景：2026-08-30 的 E2E 连续踩了多处，每一处都是同一个假设的残留——
// 「业务线一定有值，可以拿它反推空间」。逐处打补丁的方式效率极低，
// 所以这里改成一次把所有层都断言住，任何一层被改回去都立刻红。
//
// 每个子测试对应一层，注释写清楚该层失守时的**具体现象**，
// 因为这几处的失败表现完全不同，光看报错很难联想到是同一件事。
func TestBugSpaceIDUsedAtEveryLayer(t *testing.T) {
	read := func(t *testing.T, name string) string {
		t.Helper()
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", name, err)
		}
		return string(raw)
	}

	t.Run("批量建Bug不得把业务线列为必填", func(t *testing.T) {
		src := read(t, "agent_mcp_bug_batch_logic.go")
		if strings.Contains(src, "batch_defaults.primary_business_id is required") {
			t.Error("批量建 Bug 又把业务线设成必填了。\n" +
				"现象：工具 schema（batch-create-bugs.tool.ts）是 optional，模型照它省略业务线，\n" +
				"请求却在 Go 解码层被拒——「TS 说选填、Go 说必填」的层间不一致。")
		}
		// 放开必填之后必须补上孤儿守卫，否则会建出一批谁都查不到的数据
		if !strings.Contains(src, "batch_defaults.space_id") {
			t.Error("批量放开了业务线必填，却没有「业务线与 space_id 不能同时为空」的守卫")
		}
	})

	t.Run("webhook发事件必须用bug自己的space_id", func(t *testing.T) {
		src := read(t, "webhook_event_publish.go")
		total := strings.Count(src, "spaceContextForWebhookBug(ctxSvc,")
		withSpace := strings.Count(src, "spaceContextForWebhookBug(ctxSvc, nullableStringOrEmpty(bug.SpaceId),")
		if total == 0 || total != withSpace {
			t.Errorf("spaceContextForWebhookBug 有 %d 处调用，只有 %d 处传了 bug.SpaceId。\n"+
				"现象：Bug 创建校验全过、数据本该落库，却在**发 webhook 事件**时报\n"+
				"「resolve bug space: bug has no resolvable ownership field」导致整体判失败，\n"+
				"而报文里没有任何 webhook 字样，排查方向会被带到创建校验上。", total, withSpace)
		}
	})

	t.Run("未分配业务线的Bug对同空间可见_三处口径必须齐全一致", func(t *testing.T) {
		// PD 口径 2026-08-30：创建在本空间、未分配业务线的 Bug，本空间所有人可见；
		// 不得对其他空间造成打扰。
		//
		// 必须同时落在三处，缺一就会出现最难排查的不一致：
		//   permission_helpers.go   详情页  —— 缺它 = 列表看得到、点进去 403
		//   model/bugs_model.go     /api/bugs 列表
		//   query_search_logic.go   BUG 管理列表（queryengine）
		// 今天已经踩过一次「只改一条列表路径」，另一条仍然查不到。
		for _, tc := range []struct{ file, layer, marker string }{
			{"permission_helpers.go", "详情页权限", `strings.TrimSpace(bug.PrimaryBusinessId) == "" && len(scope.SpaceIDs) > 0`},
			{"../model/bugs_model.go", "/api/bugs 列表", "filter.UnassignedSpaceVisible"},
			{"query_search_logic.go", "queryengine 列表", "bb_unassigned"},
		} {
			src := read(t, tc.file)
			if !strings.Contains(src, tc.marker) {
				t.Errorf("%s（%s）缺少「未分配业务线 → 同空间可见」分支", tc.layer, tc.file)
			}
			// 必须排除协作业务线，否则等于绕过业务线授权
			if !strings.Contains(src, "hasCollaboration") && !strings.Contains(src, "bb_unassigned") {
				t.Errorf("%s 没有排除「有协作业务线」的情况，可绕过业务线授权判定", tc.layer)
			}
		}
	})

	t.Run("放行必须限定在业务线为空_不得无条件按空间放行", func(t *testing.T) {
		// 放宽比漏放危险得多：无条件按 space_id 放行会让用户看到
		// 自己无权访问的业务线下的 Bug。
		src := read(t, "permission_helpers.go")
		idx := strings.Index(src, "bugSpaceID == allowedID")
		if idx < 0 {
			t.Fatal("详情页缺少空间放行分支")
		}
		window := src[maxInt0(idx-900):idx]
		if !strings.Contains(window, `strings.TrimSpace(bug.PrimaryBusinessId) == ""`) {
			t.Error("空间放行没有与「主业务线为空」绑定，可能被放宽成无条件放行")
		}
		if !strings.Contains(window, "hasCollaboration") {
			t.Error("空间放行没有排除协作业务线")
		}
	})

	t.Run("列表放行必须先校验空间在授权范围内", func(t *testing.T) {
		// req.SpaceId 是请求参数，调用方能随便传；直接当授权凭据用就是越权。
		src := read(t, "bug_logic.go")
		if !strings.Contains(src, "func spaceInAuthorizedScope(") {
			t.Error("缺少 spaceInAuthorizedScope 校验，req.SpaceId 会被当成授权凭据")
		}
		if strings.Count(src, "spaceInAuthorizedScope(") < 3 {
			t.Error("List 与 Summary 两个入口都必须先校验授权空间，否则列表与汇总数字对不上")
		}
	})

	t.Run("附件空间归属优先用bug自己的space_id", func(t *testing.T) {
		src := read(t, "attachment_logic.go")
		if !strings.Contains(src, "if bug.SpaceId.Valid && strings.TrimSpace(bug.SpaceId.String) != \"\" {") {
			t.Error("附件的空间归属解析没有优先用 bug.space_id。\n" +
				"现象：软失败——不报错，但附件归属解析成空串，归属信息悄悄丢掉。")
		}
	})

	t.Run("空间解析器优先用bug自己的space_id", func(t *testing.T) {
		src := read(t, "bug_space_resolver.go")
		if !strings.Contains(src, "if spaceID := strings.TrimSpace(bug.SpaceId.String); bug.SpaceId.Valid && spaceID != \"\"") {
			t.Error("resolveCanonicalBugSpaceForBug 丢了 bug.space_id 短路，会退回三处推断")
		}
	})
}

func maxInt0(i int) int {
	if i < 0 {
		return 0
	}
	return i
}
