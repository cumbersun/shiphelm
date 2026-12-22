package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/competitormonitor"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestCompetitorCardTransportUsesDedicatedLarkApp(t *testing.T) {
	var settings struct{ CompetitorMonitor competitormonitor.Config }
	if err := conf.LoadFromYamlBytes([]byte(`
CompetitorMonitor:
  Enabled: true
  LongConnectionEnabled: true
  Lark:
    AppID: cli_competitor
    AppSecret: test-secret
`), &settings); err != nil {
		t.Fatal(err)
	}
	c := config.Config{CompetitorMonitor: settings.CompetitorMonitor}
	if got := competitorCardConnectionMode(c, false); got != "dedicated" {
		t.Fatalf("connection with global app disabled = %q, want dedicated", got)
	}
	c.LarkOpenAPI = config.LarkOpenAPIConf{Enabled: true, AppID: "cli_global", AppSecret: "global-secret"}
	c.LarkAbee.AppID = "cli_global"
	if got := competitorCardConnectionMode(c, true); got != "dedicated" {
		t.Fatalf("connection with unrelated Abee app = %q, want dedicated", got)
	}
	c.LarkAbee.AppID = "cli_competitor"
	s := &svc.ServiceContext{Config: c, CompetitorMonitor: &competitormonitor.Service{}}
	shared := larkabee.RuntimeConfig{Enabled: true, AppID: "cli_competitor"}
	configureCompetitorCardObserver(s, &shared)
	if shared.CardActionObserver == nil {
		t.Fatal("matching Abee connection did not receive the observer")
	}
}

func TestCompetitorCardTransportIsOptInAndSharesMatchingAbeeApp(t *testing.T) {
	var c config.Config
	c.LarkOpenAPI = config.LarkOpenAPIConf{Enabled: true, AppID: "app", AppSecret: "fake"}
	c.CompetitorMonitor.Enabled = true
	if competitorCardConnectionMode(c, false) != "disabled" {
		t.Fatal("not opt-in")
	}
	c.CompetitorMonitor.LongConnectionEnabled = true
	if competitorCardConnectionMode(c, false) != "dedicated" {
		t.Fatal("dedicated connection missing")
	}
	c.LarkAbee.AppID = "app"
	if competitorCardConnectionMode(c, true) != "shared" {
		t.Fatal("duplicate connection would steal Abee callbacks")
	}
	c.LarkAbee.AppID = "other-app"
	if competitorCardConnectionMode(c, true) != "dedicated" {
		t.Fatal("different apps must not share transport")
	}
	c.LarkOpenAPI.AppSecret = ""
	if competitorCardConnectionMode(c, false) != "disabled" {
		t.Fatal("missing credentials must not fail backend startup")
	}
}
func TestCompetitorCardObserverDoesNotReplaceUnrelatedRuntime(t *testing.T) {
	var c config.Config
	c.LarkOpenAPI = config.LarkOpenAPIConf{Enabled: true, AppID: "app", AppSecret: "fake"}
	c.LarkAbee.AppID = "app"
	c.CompetitorMonitor = competitormonitor.Config{Enabled: true, LongConnectionEnabled: true}
	s := &svc.ServiceContext{Config: c, CompetitorMonitor: &competitormonitor.Service{}}
	r := larkabee.RuntimeConfig{Enabled: true, AppID: "app"}
	configureCompetitorCardObserver(s, &r)
	if r.CardActionObserver == nil {
		t.Fatal("shared card callback not wired")
	}
	other := larkabee.RuntimeConfig{Enabled: true, AppID: "other"}
	configureCompetitorCardObserver(s, &other)
	if other.CardActionObserver != nil {
		t.Fatal("foreign app runtime changed")
	}
	StartCompetitorMonitorCardWorker(context.Background(), nil)
}
