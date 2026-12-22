package logic

import (
	"context"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

const (
	defaultIncrementalSync = 15 * time.Second
	defaultFullSync        = time.Minute
	defaultSubscribeQPS    = 50
	defaultFullStepParents = 5
	defaultWikiMinInterval = 800 * time.Millisecond
	incrementalLookback    = 5 * time.Minute
	incrementalOverlap     = 2 * time.Minute
	defaultObjRefreshAfter = 24 * time.Hour
)

// larkDocOpenAPIClient 返回云文档订阅和改写用的客户端。
// 配了 LarkDocUnfurl.AppID 与 AppSecret 时单独建客户端；都空则用 LarkOpenAPI。
// 不替换 svcCtx.LarkOpenAPIClient。
func larkDocOpenAPIClient(svcCtx *svc.ServiceContext) *larkopenapi.Client {
	if svcCtx == nil {
		return nil
	}
	appID := strings.TrimSpace(svcCtx.Config.LarkDocUnfurl.AppID)
	secret := strings.TrimSpace(svcCtx.Config.LarkDocUnfurl.AppSecret)
	switch {
	case appID == "" && secret == "":
		return svcCtx.LarkOpenAPIClient
	case appID == "" || secret == "":
		logx.Errorf("[larkdoc] LarkDocUnfurl AppID and AppSecret must both be set")
		return nil
	}
	base := strings.TrimSpace(svcCtx.Config.LarkOpenAPI.BaseURL)
	if base == "" {
		base = "https://open.larksuite.com"
	}
	open := svcCtx.Config.LarkOpenAPI
	return larkopenapi.NewClient(larkopenapi.Config{
		Enabled:            true,
		BaseURL:            base,
		AppID:              appID,
		AppSecret:          secret,
		TimeoutSeconds:     open.TimeoutSeconds,
		RenewBeforeSeconds: open.RenewBeforeSeconds,
		DefaultDeptIDType:  open.DefaultDeptIDType,
		DefaultUserIDType:  open.DefaultUserIDType,
		MaxPageSize:        open.MaxPageSize,
	})
}

// StartLarkDocUnfurlWorker 挂上改写队列；有 DefaultDB 时再租约选主跑订阅爬虫。
// 订阅不入改写队列：订上时文档里已有的裸链等下次用户编辑。
func StartLarkDocUnfurlWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Config.LarkDocUnfurl.Enabled {
		return
	}
	api := larkDocOpenAPIClient(svcCtx)
	if api == nil {
		logx.Errorf("[larkdoc] enabled but open api client is nil; events will be dropped")
		return
	}

	cfg := svcCtx.Config.LarkDocUnfurl
	debounce := time.Duration(cfg.RewriteDebounceMs) * time.Millisecond
	lookup := NewLarkCallbackLogic(ctx, svcCtx)
	rewriter := newLarkDocRewriteWorker(api, func(rawURL string) string {
		return titleForShareURL(rawURL, lookup)
	}, debounce)
	rewriter.ctx = ctx
	svcCtx.LarkDocEditQueue = rewriter
	if svcCtx.DefaultDB != nil {
		inbox := larkDocDBInbox{db: svcCtx.DefaultDB}
		svcCtx.LarkDocEventInbox = inbox
		rewriter.inbox = inbox
		rewriter.startInboxDrain(ctx)
	}

	if !api.Ready() {
		logx.Errorf("[larkdoc] rewrite queue attached but open api client is not ready; skip subscribe sync")
		return
	}
	if svcCtx.DefaultDB == nil {
		logx.Errorf("[larkdoc] rewrite queue attached but DefaultDB is nil; skip subscribe crawler")
		return
	}

	qps := cfg.SubscribeQPS
	if qps <= 0 {
		qps = defaultSubscribeQPS
	}
	steps := cfg.FullStepParents
	if steps <= 0 {
		steps = defaultFullStepParents
	}
	store := larkDocDBStore{db: svcCtx.DefaultDB}
	syncer := &larkDocSubscribeSync{
		api:             api,
		qps:             qps,
		nodes:           store,
		cursors:         store,
		fullStepParents: steps,
		wikiMinInterval: defaultWikiMinInterval,
	}
	incEvery := time.Duration(cfg.IncrementalSyncSeconds) * time.Second
	if incEvery <= 0 {
		incEvery = defaultIncrementalSync
	}
	fullEvery := time.Duration(cfg.SyncIntervalMinutes) * time.Minute
	if fullEvery <= 0 {
		fullEvery = defaultFullSync
	}

	appID := strings.TrimSpace(cfg.AppID)
	if appID == "" {
		appID = strings.TrimSpace(svcCtx.Config.LarkOpenAPI.AppID)
	}
	lease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: larkDocLeaseNameForApp(appID)}
	go runLarkAbeeWithLease(ctx, lease, newLarkAbeeHolderID(), func(leaseCtx context.Context) error {
		runLarkDocCrawler(leaseCtx, syncer, cfg.SpaceIDs, incEvery, fullEvery)
		return nil
	}, func(format string, args ...any) {
		msg := format
		if strings.HasPrefix(msg, "[lark-abee]") {
			msg = "[larkdoc]" + strings.TrimPrefix(msg, "[lark-abee]")
		}
		logx.Infof(msg, args...)
	})
	logx.Infof("[larkdoc] worker started incremental=%s full=%s qps=%d step_parents=%d", incEvery, fullEvery, qps, steps)
}

func runLarkDocCrawler(ctx context.Context, syncer *larkDocSubscribeSync, spaceIDs []string, incEvery, fullEvery time.Duration) {
	if syncer == nil {
		return
	}
	runFull := func() {
		if _, err := syncer.syncFull(ctx, spaceIDs); err != nil {
			logx.Errorf("[larkdoc] full sync err=%v", err)
		}
	}
	runInc := func() {
		if err := syncer.syncIncremental(ctx, spaceIDs, time.Now().Add(-incrementalLookback)); err != nil {
			logx.Errorf("[larkdoc] incremental sync err=%v", err)
		}
	}
	runLoop := func(every time.Duration, fn func()) {
		fn()
		if every <= 0 {
			return
		}
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				fn()
			}
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		runLoop(fullEvery, runFull)
	}()
	go func() {
		defer wg.Done()
		runLoop(incEvery, runInc)
	}()
	wg.Wait()
}
