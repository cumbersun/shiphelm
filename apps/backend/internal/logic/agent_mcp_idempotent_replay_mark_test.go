package logic

import (
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// F27：幂等命中与真正新建必须在响应和审计上可区分。
//
// 2026-09-01 实测事故：同一份 20 行表格重复导入，服务端幂等正确地一条没建，但响应与审计
// 都写 status=succeeded / "bug.create succeeded"，模型无从分辨，回执报「成功 20 条」，
// 而列表纹丝不动——数据是安全的，表达在骗人。

func TestWithIdempotentReplayMarkAddsFlagsWithoutMutatingSource(t *testing.T) {
	source := map[string]any{"id": "bug-1", "bug_no": "BUG-2469", "title": "既有 Bug"}
	marked, ok := withIdempotentReplayMark(source).(map[string]any)
	if !ok {
		t.Fatalf("对象类型的 result 必须仍然是对象，才能被 agent-mcp 的 passthrough 透出去")
	}
	if marked["idempotent_replay"] != true || marked["created"] != false {
		t.Fatalf("幂等标记缺失：%v", marked)
	}
	for _, key := range []string{"id", "bug_no", "title"} {
		if marked[key] != source[key] {
			t.Fatalf("原有业务字段被改动：%s", key)
		}
	}
	if _, leaked := source["idempotent_replay"]; leaked {
		t.Fatalf("不得就地修改调用方持有的 map")
	}
}

func TestWithIdempotentReplayMarkLeavesNonObjectResultAlone(t *testing.T) {
	// 标注是锦上添花，绝不能因为 result 不是对象就让重放本身出错。
	for _, value := range []any{nil, "plain", 42, []any{1, 2}} {
		if got := withIdempotentReplayMark(value); !jsonEqual(got, value) {
			t.Fatalf("非对象 result 必须原样返回，输入 %v 得到 %v", value, got)
		}
	}
}

func TestAgentActionResultSummaryDistinguishesIdempotentReplay(t *testing.T) {
	response := &types.AgentActionResponse{Status: "succeeded"}

	created := agentActionResultSummary(AgentAuditMeta{Intent: "bug.create"}, response)
	if created != "bug.create succeeded" {
		t.Fatalf("真正新建的摘要不应被改动，得到 %q", created)
	}

	replayed := agentActionResultSummary(AgentAuditMeta{Intent: "bug.create", IdempotentReplay: true}, response)
	if !strings.Contains(replayed, "idempotent-replay") || !strings.Contains(replayed, "nothing was created") {
		t.Fatalf("幂等重放的摘要必须明说没有新建，得到 %q", replayed)
	}
	if replayed == created {
		t.Fatalf("幂等重放与新建的摘要不得相同——这正是 F27 要修的那个歧义")
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
