package competitormonitor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile(filepath.Join("../../../../docs/architecture/contracts/competitor-monitor/examples", name))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func testMonitor() Monitor {
	return Monitor{ID: "11111111-1111-4111-8111-111111111111", SpaceID: "22222222-2222-4222-8222-222222222222", CompetitorID: "example_exchange", MappingVersion: "1.2.0", Enabled: true, ChatID: "oc_test", AllowedHosts: []string{"example.com"}, BusinessRoutes: []BusinessRoute{{BusinessID: "33333333-3333-4333-8333-333333333333", ChatID: "oc_test", TaxonomyKeys: []string{"trading.derivatives"}}}}
}
func TestReportContractExamplesAndSchemaStayAligned(t *testing.T) {
	deployed, e := os.ReadFile("report.schema.json")
	if e != nil {
		t.Fatal(e)
	}
	documented, e := os.ReadFile("../../../../docs/architecture/contracts/competitor-monitor/report.schema.json")
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(deployed, documented) {
		t.Fatal("runtime Schema drift")
	}
	files, e := filepath.Glob("../../../../docs/architecture/contracts/competitor-monitor/examples/*.json")
	if e != nil || len(files) != 7 {
		t.Fatal(files, e)
	}
	for _, p := range files {
		t.Run(filepath.Base(p), func(t *testing.T) {
			b, _ := os.ReadFile(p)
			if _, e := Decode(b, testMonitor()); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestRejectMalformedReportsAndUntrustedLinks(t *testing.T) {
	for _, kind := range []string{"missing_detail", "unknown_field", "bad_host", "duplicate_id", "wrong_channel", "uncompared_modified", "missing_source", "trailing_json"} {
		t.Run(kind, func(t *testing.T) {
			var v map[string]any
			_ = json.Unmarshal(fixture(t, "release-report.json"), &v)
			items := v["items"].([]any)
			item := items[0].(map[string]any)
			switch kind {
			case "missing_detail":
				delete(item, "detail")
			case "unknown_field":
				v["owners"] = []any{}
			case "bad_host":
				item["source"].(map[string]any)["url"] = "https://example.com.evil.test/x"
			case "duplicate_id":
				v["items"] = []any{item, item}
			case "wrong_channel":
				v["monitor_task"] = "activity_monitor"
			case "uncompared_modified":
				item["comparison_status"] = "not_compared"
			case "missing_source":
				delete(item, "source")
			}
			b, _ := json.Marshal(v)
			if kind == "trailing_json" {
				b = append(b, []byte(" {}")...)
			}
			if _, e := Decode(b, testMonitor()); e == nil {
				t.Fatal("accepted invalid payload")
			}
		})
	}
}
func TestNotificationFilteringAndCardEscaping(t *testing.T) {
	m := testMonitor()
	r, e := Decode(fixture(t, "candidate-report.json"), m)
	if e != nil {
		t.Fatal(e)
	}
	if !Eligible(r, r.Items[0], m) {
		t.Fatal("medium compared candidate must remain visible")
	}
	r.Items[0].Comparison = "not_compared"
	if Eligible(r, r.Items[0], m) {
		t.Fatal("no baseline pushed")
	}
	r.Items[0].Comparison = "compared"
	m.ConfidenceFilter = "high_only"
	if Eligible(r, r.Items[0], m) {
		t.Fatal("medium pushed as high")
	}
	m.ConfidenceFilter = ""
	r.Items[0].Summary = "<at id=all></at> injected"
	payload, e := RenderSummary(r, "delivery", r.Items, []Routing{{BusinessName: "衍生品", Owners: []Owner{{Name: "Owner", LarkUserID: "real-lark-user-id"}, {Name: "Owner", LarkUserID: "real-lark-user-id"}}}})
	if e != nil {
		t.Fatal(e)
	}
	payload = strings.ReplaceAll(strings.ReplaceAll(payload, `\u003c`, "<"), `\u003e`, ">")
	if strings.Contains(payload, "<at id=all>") || strings.Count(payload, "<at id=real-lark-user-id>") != 1 || !strings.Contains(payload, "待确认") {
		t.Fatal(payload)
	}
	detail, e := RenderDetail(r, r.Items[0])
	if e != nil || !strings.Contains(detail, "原始记录") || !strings.Contains(detail, "证据独立性") {
		t.Fatal(detail, e)
	}
}

func TestConfigRejectsAmbiguousScopes(t *testing.T) {
	if e := (Config{}).Validate(); e != nil {
		t.Fatal(e)
	}
	c := Config{Enabled: true, ServiceToken: "secret", Monitors: []Monitor{testMonitor()}}
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	c.Monitors = append(c.Monitors, testMonitor())
	if e := c.Validate(); e == nil {
		t.Fatal("duplicate monitor allowed")
	}
	c.Monitors = c.Monitors[:1]
	c.Monitors[0].AllowedHosts = []string{"*"}
	if e := c.Validate(); e == nil {
		t.Fatal("wildcard host allowed")
	}
}

func TestCardsBoundUntrustedSizeAndLinks(t *testing.T) {
	r, e := Decode(fixture(t, "release-report.json"), testMonitor())
	if e != nil {
		t.Fatal(e)
	}
	r.Items[0].Source.URL = "https://example.com/<at id=all></at>"
	detail, e := RenderDetail(r, r.Items[0])
	if e != nil {
		t.Fatal(e)
	}
	var body any
	if e = json.Unmarshal([]byte(detail), &body); e != nil {
		t.Fatal(e)
	}
	if strings.Contains(detail, "id=all") && !strings.Contains(detail, "%3C") {
		t.Fatal("URL injected markup", detail)
	}
	r.Items[0].Summary = strings.Repeat("长", 2000)
	r.Items[0].Unknowns = []string{strings.Repeat("长", 2000)}
	items := []Item{}
	routes := []Routing{}
	for n := 0; n < 10; n++ {
		items = append(items, r.Items[0])
		routes = append(routes, Routing{})
	}
	summary, e := RenderSummary(r, "job", items, routes)
	if e != nil || len(summary) > 28000 {
		t.Fatal("oversized summary", len(summary), e)
	}
}

func TestSummaryGroupsBusinessAndRetainsItemActions(t *testing.T) {
	r, e := Decode(fixture(t, "release-report.json"), testMonitor())
	if e != nil {
		t.Fatal(e)
	}
	a := r.Items[0]
	b := a
	b.ID = "another-item"
	r.Items = []Item{a, b}
	route := Routing{BusinessID: "business", BusinessName: "衍生品", Owners: []Owner{{LarkUserID: "owner-user-id", Name: "Owner"}}}
	payload, e := RenderSummary(r, "delivery", r.Items, []Routing{route, route})
	if e != nil {
		t.Fatal(e)
	}
	if strings.Count(payload, "**交易与市场**") != 1 || strings.Count(payload, "查看详情") != 2 {
		t.Fatal("business group or item actions missing", payload)
	}
}

func TestMissingPRDTemplateFieldsAreRejected(t *testing.T) {
	for _, field := range []string{"canonical_domain", "function_point_id", "claim_level", "user_visibility", "activation_state", "evidence_independence"} {
		t.Run(field, func(t *testing.T) {
			var report map[string]any
			json.Unmarshal(fixture(t, "release-report.json"), &report)
			item := report["items"].([]any)[0].(map[string]any)
			delete(item["detail"].(map[string]any), field)
			raw, _ := json.Marshal(report)
			if _, e := Decode(raw, testMonitor()); e == nil {
				t.Fatal("missing template field accepted")
			}
		})
	}
}

func TestMonitorConfigurationLoadsThroughGoZero(t *testing.T) {
	input, _ := json.Marshal(map[string]any{"CompetitorMonitor": map[string]any{"Enabled": true, "ServiceToken": "fixture-service", "Monitors": []Monitor{testMonitor()}}})
	var parsed struct {
		CompetitorMonitor Config `json:"CompetitorMonitor,optional"`
	}
	if e := conf.LoadFromYamlBytes(input, &parsed); e != nil {
		t.Fatal(e)
	}
	if e := parsed.CompetitorMonitor.Validate(); e != nil {
		t.Fatal(e)
	}
	if route, ok := parsed.CompetitorMonitor.Monitors[0].routeForTaxonomy("trading.derivatives"); !ok || route.BusinessID == "" || route.ChatID != "oc_test" {
		t.Fatal("binding was lost")
	}
}
