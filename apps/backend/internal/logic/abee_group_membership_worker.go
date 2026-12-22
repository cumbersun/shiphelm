package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

func abeeTodoMembershipRefreshInterval(minutes int) (time.Duration, error) {
	if minutes == 0 {
		return 5 * time.Minute, nil
	}
	if minutes < 1 || minutes > 60 {
		return 0, fmt.Errorf("LarkAbee.TodoMembershipRefreshMinutes must be 1..60")
	}
	return time.Duration(minutes) * time.Minute, nil
}

// StartAbeeTodoMembershipWorker keeps one complete joined-chat snapshot per
// bot application. Consumer side effects must still require a fresh snapshot
// and recheck the current group generation before acting.
func StartAbeeTodoMembershipWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil {
		return
	}
	conf := svcCtx.Config.LarkAbee
	if !conf.TodoEnabled && !conf.TodoDebugEnabled && !conf.TodoTaskCleanupEnabled && !conf.TodoLarkQueryEnabled && !conf.DailySummaryOrdinaryPrefillEnabled && !conf.DailySummaryOrdinaryEnabled && !conf.MessageReactionsEnabled {
		return
	}
	environment, appID := webhookEnvironment(svcCtx), strings.TrimSpace(conf.AppID)
	if !conf.TodoEnabled && !conf.TodoDebugEnabled && !conf.TodoTaskCleanupEnabled && !conf.TodoLarkQueryEnabled && !conf.MessageReactionsEnabled {
		var err error
		if conf.DailySummaryOrdinaryEnabled {
			_, err = validateAbeeOrdinaryPublicationConfig(environment, conf)
		} else {
			_, err = validateAbeeOrdinaryPrefillConfig(environment, conf)
		}
		if err != nil {
			logx.Severef("[abee-todo-membership] disabled: ordinary prefill scope invalid: %v", err)
			return
		}
	}
	if conf.TodoEnabled && conf.TodoDebugEnabled || (conf.TodoDebugEnabled && environment != "test") {
		logx.Severef("[abee-todo-membership] disabled: formal and debug modes must be isolated; debug requires test")
		return
	}
	interval, err := abeeTodoMembershipRefreshInterval(conf.TodoMembershipRefreshMinutes)
	if err != nil || appID == "" || svcCtx.DefaultDB == nil || svcCtx.LarkAbeeOpenAPIClient == nil || !svcCtx.LarkAbeeOpenAPIClient.Ready() {
		logx.Severef("[abee-todo-membership] disabled: invalid interval or missing app, database or Lark client: %v", err)
		return
	}
	store := repo.NewAbeeGroupMembershipRepository(svcCtx.DefaultDB)
	lister := svcCtx.LarkAbeeOpenAPIClient
	sum := sha256.Sum256([]byte(environment + "|" + appID))
	lease := larkAbeeDBLeaseStore{db: svcCtx.DefaultDB, name: "lark-abee-todo-membership-" + hex.EncodeToString(sum[:12])}
	holder := newLarkAbeeHolderID()
	go runLarkAbeeWithLease(ctx, lease, holder, func(runCtx context.Context) error {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			// Record the start of pagination as the conservative freshness time.
			// A slow or failed read can never make an older list appear newer.
			observedAt := time.Now()
			if count, err := RefreshAbeeGroupMembership(runCtx, lister, store, environment, appID, observedAt); err != nil {
				if runCtx.Err() == nil {
					logx.Errorf("[abee-todo-membership] refresh failed: %v", err)
				}
			} else {
				logx.Infof("[abee-todo-membership] refreshed joined chats: count=%d", count)
			}
			select {
			case <-runCtx.Done():
				return nil
			case <-ticker.C:
			}
		}
	}, func(format string, args ...any) { logx.Infof(format, args...) })
}
