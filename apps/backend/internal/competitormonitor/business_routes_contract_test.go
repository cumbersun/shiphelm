package competitormonitor

import (
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestBusinessRoutesLoadsJSONAndYAML(t *testing.T) {
	for name, input := range map[string]string{
		"JSON": `{
  "Enabled": true, "ServiceToken": "test-token",
  "Monitors": [{
    "ID": "11111111-1111-4111-8111-111111111111",
    "SpaceID": "22222222-2222-4222-8222-222222222222",
    "CompetitorID": "example_exchange", "MappingVersion": "1.2.0",
    "AllowedHosts": ["example.com"], "Enabled": true,
    "BusinessRoutes": [{
      "BusinessID": "33333333-3333-4333-8333-333333333333",
      "ChatID": "oc_derivatives", "TaxonomyKeys": ["trading.derivatives", "trading.options"]
    }]
  }]
}`,
		"YAML": `
Enabled: true
ServiceToken: test-token
Monitors:
  - ID: 11111111-1111-4111-8111-111111111111
    SpaceID: 22222222-2222-4222-8222-222222222222
    CompetitorID: example_exchange
    MappingVersion: "1.2.0"
    AllowedHosts: [example.com]
    Enabled: true
    BusinessRoutes:
      - BusinessID: 33333333-3333-4333-8333-333333333333
        ChatID: oc_derivatives
        TaxonomyKeys: [trading.derivatives, trading.options]
`,
	} {
		t.Run(name, func(t *testing.T) {
			var c Config
			if err := conf.LoadFromYamlBytes([]byte(input), &c); err != nil {
				t.Fatal(err)
			}
			if err := c.Validate(); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"trading.derivatives", "trading.options"} {
				business, chat := c.Monitors[0].itemDestination(Item{Taxonomy: &key})
				if business != "33333333-3333-4333-8333-333333333333" || chat != "oc_derivatives" {
					t.Fatal("BusinessRoutes not applied", business, chat)
				}
			}
		})
	}
}

func TestBusinessRoutesRejectsAmbiguousOrIncompleteEntries(t *testing.T) {
	base := testMonitor().BusinessRoutes[0]
	for _, tc := range []struct {
		name   string
		routes []BusinessRoute
	}{
		{name: "empty taxonomy list", routes: []BusinessRoute{{BusinessID: base.BusinessID, ChatID: base.ChatID}}},
		{name: "unknown taxonomy", routes: []BusinessRoute{{BusinessID: base.BusinessID, ChatID: base.ChatID, TaxonomyKeys: []string{"invented.key"}}}},
		{name: "duplicate key in one business", routes: []BusinessRoute{{BusinessID: base.BusinessID, ChatID: base.ChatID, TaxonomyKeys: []string{"trading.derivatives", "trading.derivatives"}}}},
		{name: "duplicate business", routes: []BusinessRoute{base, {BusinessID: base.BusinessID, ChatID: "oc_another_group", TaxonomyKeys: []string{"trading.spot"}}}},
		{name: "key in two businesses", routes: []BusinessRoute{base, {BusinessID: secondBusiness, ChatID: "oc_options", TaxonomyKeys: []string{"trading.derivatives"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testMonitor()
			m.BusinessRoutes = tc.routes
			c := Config{Enabled: true, ServiceToken: "test-token", Monitors: []Monitor{m}}
			if err := c.Validate(); err == nil {
				t.Fatal("ambiguous/incomplete route configuration was accepted")
			}
		})
	}
}

func TestEnabledMonitorCanReceiveSkillSnapshotsWithoutNacosRoutes(t *testing.T) {
	m := testMonitor()
	m.BusinessRoutes = nil
	if err := (Config{Enabled: true, ServiceToken: "test", Monitors: []Monitor{m}}).Validate(); err != nil {
		t.Fatal(err)
	}
}
