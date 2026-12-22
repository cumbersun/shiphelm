package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

// 扇出规划的三条硬规矩，每条都对应一次真丢过的事件（2026-09-15 test 库 outbox 91023）：
//
//  1. 被移出关注人/经办人的人要收到"你被移出了"这一条——判定看的是改完之后的对象，不补就永远收不到。
//  2. 有订阅者却没生成投递的行，必须在 SkipSummary 里留下原因，不许静默丢。
//  3. 没人订阅这种事件的行不算"跳过"（那是正常的零成本路径）。
func TestPlanUserFanoutNotifiesRemovedWatcher(t *testing.T) {
	prev := `{"bugNo":"BUG-1","title":"t","status":"handling","watchers":[{"id":"u1","name":"甲"},{"id":"u2","name":"乙"}]}`
	svcCtx := newWebhookTestServiceContext(&fakeRepoWithPrevStatus{fakeWebhookRepo: &fakeWebhookRepo{}, prev: prev})
	logic := NewWebhookLogic(context.Background(), svcCtx)
	// 改完之后 u1 已不在名单上：真判定会说"无关"
	logic.audienceForTest = func(_, _ string, _ []string) []string { return nil }

	row := repo.NexusOutboxRow{
		ID: 91023, EventType: "bug.updated", ObjectType: "bug", ObjectID: "b1",
		Payload: json.RawMessage(`{"eventId":"e1","eventType":"bug.updated","actor":{"id":"u9","name":"丙"},
			"payload":{"bugNo":"BUG-1","title":"t","status":"handling","watchers":[{"id":"u2","name":"乙"}]}}`),
	}
	subs := []repo.WebhookSubscriptionRecord{
		{ID: "s1", ScopeID: "u1", Events: repo.JSONBytes(`["bug.updated"]`)},
		{ID: "s3", ScopeID: "u3", Events: repo.JSONBytes(`["bug.updated"]`)}, // 无关的人，不能因为别人被移出就收到
	}
	plan := logic.planUserFanout([]repo.NexusOutboxRow{row}, subs)
	if len(plan.Items) != 1 || plan.Items[0].SubscriptionID != "s1" {
		t.Fatalf("被移出的关注人 u1 应收到且只有他收到，得到 %+v", plan.Items)
	}
	if plan.SkipSummary != "" {
		t.Fatalf("有人收到就不算跳过，SkipSummary = %q", plan.SkipSummary)
	}
	var env map[string]any
	_ = json.Unmarshal(plan.Items[0].Row.Payload, &env)
	lines, _ := env["change_lines"].([]any)
	if len(lines) != 1 || lines[0] != "关注人：−甲" {
		t.Fatalf("change_lines = %v", lines)
	}
}

func TestPlanUserFanoutRecordsSkipReasons(t *testing.T) {
	svcCtx := newWebhookTestServiceContext(&fakeRepoWithPrevStatus{fakeWebhookRepo: &fakeWebhookRepo{}})
	logic := NewWebhookLogic(context.Background(), svcCtx)
	logic.audienceForTest = func(_, _ string, _ []string) []string { return nil }

	rows := []repo.NexusOutboxRow{
		{ID: 1, EventType: "bug.updated", ObjectType: "bug", ObjectID: "b1", Payload: json.RawMessage(`{"payload":{"title":"x"}}`)},
		{ID: 2, EventType: "bug.updated", ObjectType: "bug", ObjectID: "b2", Payload: json.RawMessage(`{"payload":{"title":"y"}}`)},
		{ID: 3, EventType: "node.updated", ObjectType: "node", Payload: json.RawMessage(`{"payload":{}}`)},       // 定位不到对象
		{ID: 4, EventType: "space.updated", ObjectType: "space", ObjectID: "sp", Payload: json.RawMessage(`{}`)}, // 没人订阅：不算跳过
	}
	subs := []repo.WebhookSubscriptionRecord{{ID: "s1", ScopeID: "u1", Events: repo.JSONBytes(`["bug.updated","node.updated"]`)}}
	plan := logic.planUserFanout(rows, subs)
	if len(plan.Items) != 0 {
		t.Fatalf("不该有投递，得到 %d 条", len(plan.Items))
	}
	if plan.SkipSummary != "audience_empty:bug.updated=2,no_object:node.updated=1" {
		t.Fatalf("SkipSummary = %q", plan.SkipSummary)
	}
	if strings.Contains(plan.SkipSummary, "space") {
		t.Fatalf("没人订阅的事件不该记成跳过：%q", plan.SkipSummary)
	}
}
