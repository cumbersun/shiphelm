package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func boolPtr(v bool) *bool { return &v }

// TestWebhookWorkerPlanDecouplesUserFanoutFromLegacySwitch 守住 2026-09-15 在 test 上踩到的坑：
// 老路径（预置 Nexus 订阅）正在下线，Webhook.Enabled/WorkerEnabled 被关掉，
// 结果 StartWebhookWorker 直接 return，个人推送的扇出循环一次都没跑过——
// 配置开着、接口 200、页面不报错，但消息永远发不出来。
func TestWebhookWorkerPlanDecouplesUserFanoutFromLegacySwitch(t *testing.T) {
	t.Parallel()

	userOn := config.WebhookUserSubscriptionsConf{Enabled: boolPtr(true)}
	userOff := config.WebhookUserSubscriptionsConf{}

	cases := []struct {
		name          string
		conf          config.WebhookConf
		wantLegacy    bool
		wantUserFan   bool
		wantShouldRun bool
	}{
		{
			name:          "老路径关着但个人推送开着：必须启动",
			conf:          config.WebhookConf{Enabled: boolPtr(false), UserSubscriptions: userOn},
			wantLegacy:    false,
			wantUserFan:   true,
			wantShouldRun: true,
		},
		{
			name:          "WorkerEnabled=false 但个人推送开着：同样必须启动",
			conf:          config.WebhookConf{WorkerEnabled: boolPtr(false), UserSubscriptions: userOn},
			wantLegacy:    false,
			wantUserFan:   true,
			wantShouldRun: true,
		},
		{
			name:          "两边都关：才允许不启动",
			conf:          config.WebhookConf{Enabled: boolPtr(false), UserSubscriptions: userOff},
			wantLegacy:    false,
			wantUserFan:   false,
			wantShouldRun: false,
		},
		{
			name:          "老路径开着、个人推送没配：老行为一个字不变",
			conf:          config.WebhookConf{UserSubscriptions: userOff},
			wantLegacy:    true,
			wantUserFan:   false,
			wantShouldRun: true,
		},
		{
			name:          "两边都开",
			conf:          config.WebhookConf{UserSubscriptions: userOn},
			wantLegacy:    true,
			wantUserFan:   true,
			wantShouldRun: true,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			legacy, userFan, start := webhookWorkerPlan(tc.conf)
			if legacy != tc.wantLegacy || userFan != tc.wantUserFan || start != tc.wantShouldRun {
				t.Fatalf("legacy=%v userFanout=%v start=%v，期望 legacy=%v userFanout=%v start=%v",
					legacy, userFan, start, tc.wantLegacy, tc.wantUserFan, tc.wantShouldRun)
			}
		})
	}
}
