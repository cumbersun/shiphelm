package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

func StartWebhookWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || svcCtx.WebhookRepo == nil {
		return
	}
	// 老路径（预置 Nexus 订阅）的开关，与个人推送的开关**各管各的**。
	//
	// 2026-09-15 在 test 上踩到：老路径正在下线，`Webhook.Enabled/WorkerEnabled` 被关掉了，
	// 于是 StartWebhookWorker 直接 return——个人推送的配置明明开着、接口也正常，
	// 扇出循环却一次都没跑过，页面上永远收不到消息，而且**不报任何错**。
	// prod 的老路径下线得更早，照原样发上去会是同一个静默失效。
	//
	// 拆开之后：老路径关着时不跑 dispatch/retention（它那套一行都不碰），
	// 但只要个人推送开着，扇出循环和投递循环照跑——投递循环是两边共用的，
	// 没有它，个人推送的消息只会堆在 webhook_deliveries 里发不出去。
	legacyEnabled, userFanoutEnabled, shouldStart := webhookWorkerPlan(svcCtx.Conf().Webhook)
	if !shouldStart {
		return
	}
	dispatchInterval := webhookInterval(svcCtx.Conf().Webhook.DispatchIntervalSeconds, 5*time.Second)
	deliveryInterval := webhookInterval(svcCtx.Conf().Webhook.DeliveryIntervalSeconds, 5*time.Second)
	retentionInterval := webhookInterval(svcCtx.Conf().Webhook.RetentionIntervalSeconds, time.Hour)
	initialDelay := webhookDelay(svcCtx.Conf().Webhook.InitialDelaySeconds)
	batchSize := svcCtx.Conf().Webhook.BatchSize
	if batchSize <= 0 || batchSize > 100 {
		batchSize = 50
	}

	// 个人推送扇出（REQ-3732）：老路径三条循环之外的第四条。
	// 它只读 nexus_outbox、只写 lane='user' 的行，与老循环各走各的。
	userFanoutInterval := webhookInterval(svcCtx.Conf().Webhook.UserSubscriptions.ResolvedFanoutIntervalSeconds(), 5*time.Second)

	go func() {
		// 零值 Ticker 的 C 是 nil channel，接收它会永远阻塞——用它给关掉的循环占位，
		// select 里就不必为每条循环写一遍 if。
		dispatchTicker, deliveryTicker, retentionTicker, userFanoutTicker := &time.Ticker{}, &time.Ticker{}, &time.Ticker{}, &time.Ticker{}
		if legacyEnabled {
			dispatchTicker = time.NewTicker(dispatchInterval)
			retentionTicker = time.NewTicker(retentionInterval)
			defer dispatchTicker.Stop()
			defer retentionTicker.Stop()
		}
		// 投递循环两边共用：老路径开着要用它发预置订阅的消息，
		// 个人推送开着也要用它把扇出生成的投递真正发出去。
		if legacyEnabled || userFanoutEnabled {
			deliveryTicker = time.NewTicker(deliveryInterval)
			defer deliveryTicker.Stop()
		}
		if userFanoutEnabled {
			userFanoutTicker = time.NewTicker(userFanoutInterval)
			defer userFanoutTicker.Stop()
		}
		logx.Infof("[webhook] worker started legacy=%v user_fanout=%v fanout_interval=%s delivery_interval=%s",
			legacyEnabled, userFanoutEnabled, userFanoutInterval, deliveryInterval)
		runUserFanout := func() {
			created, err := NewWebhookLogic(ctx, svcCtx).FanoutUserSubscriptions()
			if err != nil {
				logx.Errorf("[webhook] user fanout: %v", err)
				return
			}
			if created > 0 {
				logx.Infof("[webhook] user fanout created_deliveries=%d", created)
			}
		}
		runDispatch := func() {
			recovered, err := svcCtx.WebhookRepo.RecoverOrphanedDispatchedEvents(ctx, batchSize)
			if err != nil {
				logx.Errorf("[webhook] recover orphaned dispatched events: %v", err)
			} else if recovered > 0 {
				logx.Infof("[webhook] recovered_orphaned_dispatched_events=%d", recovered)
			}
			if _, err := NewWebhookLogic(ctx, svcCtx).DispatchPendingEvents(batchSize); err != nil {
				logx.Errorf("[webhook] dispatch pending events: %v", err)
			}
		}
		runDeliveries := func() {
			if _, err := NewWebhookLogic(ctx, svcCtx).RunDueDeliveries(batchSize); err != nil {
				logx.Errorf("[webhook] run due deliveries: %v", err)
			}
		}
		runRetention := func() {
			removed, err := svcCtx.WebhookRepo.CleanupRetention(ctx, svcCtx.Conf().Webhook.EventRetentionDays, svcCtx.Conf().Webhook.AttemptRetentionDays, batchSize)
			if err != nil {
				logx.Errorf("[webhook] cleanup retention: %v", err)
				return
			}
			if removed.DeletedEvents > 0 || removed.DeletedAttempts > 0 {
				logx.Infof("[webhook] cleanup retention: deleted_events=%d deleted_attempts=%d", removed.DeletedEvents, removed.DeletedAttempts)
			}
		}
		if initialDelay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(initialDelay):
			}
		}
		if legacyEnabled {
			runDispatch()
		}
		if legacyEnabled || userFanoutEnabled {
			runDeliveries()
		}
		if userFanoutEnabled {
			runUserFanout()
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-dispatchTicker.C:
				runDispatch()
			case <-deliveryTicker.C:
				runDeliveries()
			case <-retentionTicker.C:
				runRetention()
			case <-userFanoutTicker.C:
				runUserFanout()
			}
		}
	}()
}

func webhookWorkerEnabled(conf config.WebhookConf) bool {
	// 总开关关闭时连投递 worker 也不跑。
	if conf.Enabled != nil && !*conf.Enabled {
		return false
	}
	if conf.WorkerEnabled == nil {
		return true
	}
	return *conf.WorkerEnabled
}

func webhookInterval(seconds int, fallback time.Duration) time.Duration {
	if seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

func webhookDelay(seconds int) time.Duration {
	if seconds <= 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// webhookWorkerPlan 决定 worker 该跑哪几条循环。
//
// 抽成纯函数只为一件事：让单测能钉住「老路径关着、个人推送开着 → 仍然要启动」。
// 这条一旦回归，表现是配置全对、接口全通、页面不报错，但消息永远发不出来——
// 静默失效最难查，必须有测试守着。
func webhookWorkerPlan(conf config.WebhookConf) (legacy bool, userFanout bool, start bool) {
	legacy = webhookWorkerEnabled(conf)
	userFanout = conf.UserSubscriptions.ResolvedEnabled()
	return legacy, userFanout, legacy || userFanout
}
