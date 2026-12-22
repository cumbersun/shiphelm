package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

// 个人扇出与老 dispatch 循环的隔离守卫。
//
// 用户扇出直接把行写进 webhook_events / webhook_deliveries，与老循环共用同两张表。
// 隔离靠两层，**两层都要钉住**——将来有人改其中一层时，这两条测试会先红：
//
//	第一层：写入时 status='dispatched'，老循环只捡 status='pending'；
//	第二层：老循环的 scope 匹配对 scope_type='user' 落到 default 分支返回 false。
//
// 只钉一层的话，另一层被误删时会静默失效：个人订阅的事件被老循环按 Nexus 的规则
// 重新匹配一遍，轻则重复投递，重则投到别人的订阅上。

func TestUserFanoutRowsUseDispatchedStatusAndUserLane(t *testing.T) {
	if repo.WebhookEventDispatched != "dispatched" {
		t.Fatalf("老 dispatch 循环按 status='pending' 取行，用户行必须写成 dispatched，当前常量是 %q", repo.WebhookEventDispatched)
	}
	if repo.WebhookLaneUser != "user" {
		t.Fatalf("用户泳道常量被改成了 %q，与迁移脚本和老循环的默认泳道不再隔离", repo.WebhookLaneUser)
	}
	if repo.WebhookLaneUser == "default" {
		t.Fatal("用户泳道不能与预置订阅共用 default")
	}
}

// TestLegacyScopeMatcherIgnoresUserScope 第二层隔离。
//
// subscriptionScopeMatchesEnvelopeOnly 是老循环判"这条事件归不归这条订阅"的入口。
// 个人范围必须落到 default 分支返回 false——它天然不认识 user，
// 但这是**隐式**的，加一条 case 就会被破坏，所以显式测住。
func TestLegacyScopeMatcherIgnoresUserScope(t *testing.T) {
	sub := repo.WebhookSubscriptionRecord{
		ScopeType: repo.WebhookScopeTypeUser,
		ScopeID:   "user-1",
	}
	event := repo.WebhookEventRecord{
		ScopeType: "space",
		ScopeID:   "space-1",
		Payload:   []byte(`{"scope":{"spaceId":"space-1"}}`),
	}
	if repo.SubscriptionScopeMatchesEnvelopeOnlyForTest(sub, event) {
		t.Fatal("老循环的 scope 匹配不应命中个人订阅——个人推送只能由扇出循环生成投递")
	}
}

func TestFanoutObjectOfFallsBackThroughThreeLevels(t *testing.T) {
	cases := []struct {
		name     string
		row      repo.NexusOutboxRow
		wantType string
		wantID   string
	}{
		{
			name:     "object_type/object_id 齐全时直接用",
			row:      repo.NexusOutboxRow{EventType: "requirement.updated", ObjectType: "requirement", ObjectID: "req-1"},
			wantType: "requirement", wantID: "req-1",
		},
		{
			name:     "退回 aggregate_*",
			row:      repo.NexusOutboxRow{EventType: "bug.updated", AggregateType: "bug", AggregateID: "bug-1"},
			wantType: "bug", wantID: "bug-1",
		},
		{
			name:     "再退回事件名前缀 + payload.id",
			row:      repo.NexusOutboxRow{EventType: "work_item.created", Payload: []byte(`{"id":"wi-1"}`)},
			wantType: "work_item", wantID: "wi-1",
		},
		{
			name:     "什么都定位不到时返回空 id，调用方据此跳过",
			row:      repo.NexusOutboxRow{EventType: "requirement.updated", Payload: []byte(`{}`)},
			wantType: "requirement", wantID: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotType, gotID := fanoutObjectOf(tc.row)
			if gotType != tc.wantType || gotID != tc.wantID {
				t.Fatalf("fanoutObjectOf = (%q,%q), want (%q,%q)", gotType, gotID, tc.wantType, tc.wantID)
			}
		})
	}
}

func TestDeliveryStatusTextIsHumanReadable(t *testing.T) {
	// confirmed=true：我们确认对方收下了。
	for status, want := range map[string]string{
		repo.WebhookDeliverySucceeded:   "已送达",
		repo.WebhookDeliveryRetryWait:   "未送达，稍后自动重试",
		repo.WebhookDeliveryFailedFinal: "投递失败（已停止重试）",
	} {
		if got := deliveryStatusText(status, true); got != want {
			t.Fatalf("deliveryStatusText(%q, true) = %q, want %q", status, got, want)
		}
	}
	// confirmed=false：只知道对方回了 2xx，不许说「已送达」。
	if got := deliveryStatusText(repo.WebhookDeliverySucceeded, false); got == "已送达" {
		t.Fatalf("没有判据时把 2xx 说成了已送达：%q", got)
	}
}
