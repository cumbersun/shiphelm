package config

import (
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/competitormonitor"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestCompetitorMonitorRejectsIncompleteDedicatedLarkCredentials(t *testing.T) {
	const enabledMonitor = "CompetitorMonitor:\n  Enabled: true\n  ServiceToken: test-token\n  Lark: "
	for _, tc := range []struct{ name, app string }{
		{"missing secret", "{AppID: cli_competitor}"},
		{"missing app ID", "{AppSecret: test-secret}"},
		{"empty block", "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c struct{ CompetitorMonitor competitormonitor.Config }
			if err := conf.LoadFromYamlBytes([]byte(enabledMonitor+tc.app+"\n"), &c); err != nil {
				t.Fatal(err)
			}
			if err := c.CompetitorMonitor.Validate(); err == nil {
				t.Fatal("incomplete dedicated credentials accepted")
			}
		})
	}
}

func TestCompetitorMonitorLoadsNacosYAML(t *testing.T) {
	var c Config
	err := conf.LoadFromYamlBytes([]byte(`
Name: monitor-config-test
Host: 127.0.0.1
Port: 8080
Inner:
  Name: monitor-inner
  Host: 127.0.0.1
  Port: 8081
CompetitorMonitor:
  Enabled: true
  ServiceToken: nacos-test-token
  AllowedHosts: [example.com]
  MonitorID: "11111111-1111-4111-8111-111111111111"
  SpaceID: "22222222-2222-4222-8222-222222222222"
  Lark:
    AppID: cli_competitor
    AppSecret: test-secret
`), &c)
	if err != nil {
		t.Fatal(err)
	}
	if !c.CompetitorMonitor.Enabled || c.CompetitorMonitor.ServiceToken != "nacos-test-token" || c.CompetitorMonitor.MonitorID != "11111111-1111-4111-8111-111111111111" {
		t.Fatal("Nacos monitor configuration was not decoded")
	}
	if err := c.CompetitorMonitor.Validate(); err != nil {
		t.Fatal("Nacos shared host configuration was rejected", err)
	}
	if len(c.CompetitorMonitor.AllowedHosts) != 1 || c.CompetitorMonitor.AllowedHosts[0] != "example.com" {
		t.Fatal("Nacos shared hosts were not decoded")
	}
	app := c.CompetitorMonitorLark()
	if !app.Enabled || app.AppID != "cli_competitor" || app.AppSecret != "test-secret" || app.BaseURL != "https://open.larksuite.com" {
		t.Fatal("Nacos dedicated Lark credentials were not decoded")
	}
}
func TestCompetitorMonitorNacosRotationRejectsEmptyToken(t *testing.T) {
	var live Config
	live.Name = "monitor-reload-test"
	live.Mode = "dev"
	live.Auth = AuthConfig{DisableMiddleware: true, HookUserId: "test-user"}
	live.CompetitorMonitor = competitormonitor.Config{Enabled: true, ServiceToken: "old-test-token"}
	invalid := live
	invalid.CompetitorMonitor.ServiceToken = ""
	rotated := live
	rotated.CompetitorMonitor.ServiceToken = "new-test-token"
	snapshots := []Config{invalid, rotated, rotated}
	ticks := make(chan time.Time, len(snapshots))
	for range snapshots {
		ticks <- time.Time{}
	}
	close(ticks)
	reads, applied := 0, 0
	runNacosHotReload(func(next *Config) { live = *next; applied++ }, func() (*Config, error) {
		if reads == 1 && live.CompetitorMonitor.ServiceToken != "old-test-token" {
			t.Fatal("empty token replaced valid configuration")
		}
		next := snapshots[reads]
		reads++
		return &next, nil
	}, ticks)
	if applied != 1 || live.CompetitorMonitor.ServiceToken != "new-test-token" {
		t.Fatalf("expected one valid rotation, got %d updates", applied)
	}
}

func TestCompetitorMonitorBusinessRoutesHotReloadRejectsIncompleteRouting(t *testing.T) {
	const business = "33333333-3333-4333-8333-333333333333"
	var live Config
	live.Name = "monitor-routing-reload-test"
	live.Mode = "dev"
	live.Auth = AuthConfig{DisableMiddleware: true, HookUserId: "test-user"}
	m := competitormonitor.Monitor{
		ID: "11111111-1111-4111-8111-111111111111", SpaceID: "22222222-2222-4222-8222-222222222222",
		CompetitorID: "example_exchange", MappingVersion: "1.2.0", AllowedHosts: []string{"example.com"},
		Enabled: true, ChatID: "oc_deprecated_total",
		BusinessRoutes: []competitormonitor.BusinessRoute{{BusinessID: business, ChatID: "oc_old_business", TaxonomyKeys: []string{"trading.derivatives"}}},
	}
	live.CompetitorMonitor = competitormonitor.Config{Enabled: true, ServiceToken: "test-token", Monitors: []competitormonitor.Monitor{m}}
	invalid, rotated := live, live
	missing, updated := m, m
	missing.BusinessRoutes = []competitormonitor.BusinessRoute{{BusinessID: business, TaxonomyKeys: []string{"trading.derivatives"}}}
	updated.BusinessRoutes = []competitormonitor.BusinessRoute{{BusinessID: business, ChatID: "oc_new_business", TaxonomyKeys: []string{"trading.derivatives"}}}
	invalid.CompetitorMonitor.Monitors = []competitormonitor.Monitor{missing}
	rotated.CompetitorMonitor.Monitors = []competitormonitor.Monitor{updated}
	snapshots := []Config{invalid, rotated, rotated}
	ticks := make(chan time.Time, len(snapshots))
	for range snapshots {
		ticks <- time.Time{}
	}
	close(ticks)
	reads, applied := 0, 0
	runNacosHotReload(func(next *Config) { live = *next; applied++ }, func() (*Config, error) {
		if reads == 1 && live.CompetitorMonitor.Monitors[0].BusinessRoutes[0].ChatID != "oc_old_business" {
			t.Fatal("incomplete routing replaced the valid snapshot")
		}
		next := snapshots[reads]
		reads++
		return &next, nil
	}, ticks)
	if applied != 1 || live.CompetitorMonitor.Monitors[0].BusinessRoutes[0].ChatID != "oc_new_business" {
		t.Fatalf("expected exactly one business chat update, got %d", applied)
	}
}
