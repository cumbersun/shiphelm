package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

// Startup-only transport selection avoids competing consumers for a shared app.
// Nacos can disable callback processing immediately; enable/app changes require restart.
func competitorCardConnectionMode(c config.Config, abeeEnabled bool) string {
	app := c.CompetitorMonitorLark()
	if !c.CompetitorMonitor.Enabled || !c.CompetitorMonitor.LongConnectionEnabled || !app.Enabled || strings.TrimSpace(app.AppID) == "" || strings.TrimSpace(app.AppSecret) == "" {
		return "disabled"
	}
	if abeeEnabled && strings.TrimSpace(c.LarkAbee.AppID) == strings.TrimSpace(app.AppID) {
		return "shared"
	}
	return "dedicated"
}
func configureCompetitorCardObserver(s *svc.ServiceContext, runtime *larkabee.RuntimeConfig) {
	if s == nil || s.CompetitorMonitor == nil || runtime == nil {
		return
	}
	c := s.Config
	if competitorCardConnectionMode(c, runtime.Enabled) == "shared" && strings.TrimSpace(runtime.AppID) == strings.TrimSpace(c.CompetitorMonitorLark().AppID) {
		runtime.CardActionObserver = s.CompetitorMonitor.CardActionCallback
	}
}
func StartCompetitorMonitorCardWorker(ctx context.Context, s *svc.ServiceContext) {
	if s == nil || s.CompetitorMonitor == nil {
		return
	}
	c := s.Config
	mode := competitorCardConnectionMode(c, buildLarkAbeeRuntimeConfig(c).Enabled)
	if mode == "disabled" {
		return
	}
	if mode == "shared" {
		logx.Info("[competitor-monitor] sharing Abee app connection for card callbacks")
		return
	}
	if s.DefaultDB == nil {
		logx.Error("[competitor-monitor] card connection disabled: lease database unavailable")
		return
	}
	holder := newLarkAbeeHolderID()
	app := c.CompetitorMonitorLark()
	// Same app-scoped lease as Abee: multiple replicas/lanes must never compete.
	store := larkAbeeDBLeaseStore{db: s.DefaultDB, name: larkAbeeLeaseNameForApp(app.AppID)}
	go runLarkAbeeWithLease(ctx, store, holder, func(runCtx context.Context) error {
		return s.CompetitorMonitor.RunCardConnection(runCtx, app.AppID, app.AppSecret, app.BaseURL)
	}, func(string, ...any) {
		logx.Info("[competitor-monitor] card connection election/retry; HTTP service unaffected")
	})
}
