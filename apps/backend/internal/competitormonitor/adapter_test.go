package competitormonitor

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the actual executor adapter, production Schema and notification service.
// Raw fixtures preserve Skill field names; the model never emits Report/Item.
func TestSkillAdapterToNotificationContractAndDelivery(t *testing.T) {
	root := "../../../.."
	fixtures := filepath.Join(root, "docs/architecture/contracts/competitor-monitor/skill-examples")
	for _, kind := range []string{"release", "activity"} {
		t.Run(kind, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "request.json")
			// The report persistence layer supplies real per-record block anchors.
			// Verify the adapter, receiver and outgoing card retain them verbatim.
			linksExample := "published-links.example.json"
			if kind == "release" {
				linksExample = "links-original.example.json"
			}
			linksRaw, err := os.ReadFile(filepath.Join(fixtures, linksExample))
			if err != nil {
				t.Fatal(err)
			}
			var links map[string]json.RawMessage
			if err := json.Unmarshal(linksRaw, &links); err != nil {
				t.Fatal(err)
			}
			var records map[string]string
			if err := json.Unmarshal(links["records"], &records); err != nil {
				t.Fatal(err)
			}
			links["records"], _ = json.Marshal(records)
			linksRaw, _ = json.Marshal(links)
			linksPath := filepath.Join(t.TempDir(), "links.json")
			if err := os.WriteFile(linksPath, linksRaw, 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{filepath.Join(root, "scripts/competitor_monitor/adapter.py"),
				"--run", filepath.Join(fixtures, kind+"-run.json"),
				"--context", filepath.Join(fixtures, "published-context.example.json"),
				"--mapping", filepath.Join(fixtures, "mapping.example.md"),
				"--links", linksPath, "--routes", filepath.Join(fixtures, "routes.example.json"), "--output", output}
			if kind == "release" {
				args = append(args, "--findings", filepath.Join(fixtures, "release-findings.json"), "--events", filepath.Join(fixtures, "release-events.json"))
			} else {
				args = append(args, "--campaigns", filepath.Join(fixtures, "activity-campaigns.json"), "--signals", filepath.Join(fixtures, "activity-signals.json"))
			}
			if b, err := exec.Command("python3", args...).CombinedOutput(); err != nil {
				t.Fatalf("adapter: %s: %v", b, err)
			}
			raw, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			report, err := Decode(raw, testMonitor())
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Items) != 1 {
				t.Fatal(report)
			}
			s, dir, messenger := testService(t)
			// Activity and release fixtures have distinct taxonomy keys. Both must
			// be explicitly bound; an unbound item no longer falls back to a total chat.
			c := s.Config()
			c.Monitors[0].BusinessRoutes = []BusinessRoute{{BusinessID: testMonitor().BusinessRoutes[0].BusinessID, ChatID: "oc_test", TaxonomyKeys: []string{*report.Items[0].Taxonomy}}}
			s.Config = func() Config { return c }
			saved, dup, err := s.Accept(context.Background(), raw)
			if err != nil || dup {
				t.Fatal(saved, dup, err)
			}
			if err = s.Prepare(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err = s.DispatchOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if messenger.sends != 1 || dir.calls != 1 || !strings.Contains(messenger.content, "real-lark-user-id") {
				t.Fatal("missing Owner notification", messenger.content)
			}
			item := report.Items[0]
			if kind == "release" && (item.Original == nil || item.Original.Confidence != "高" ||
				!strings.Contains(messenger.content, "下单滑点") ||
				!strings.Contains(messenger.content, "　高")) {
				t.Fatal("original record confidence was not sent with the card", messenger.content)
			}
			u, err := url.Parse(item.Source.URL)
			if err != nil || u.Fragment == "" || item.Source.URL != records[item.Source.ID] {
				t.Fatalf("source section anchor lost: %s", item.Source.URL)
			}
			if !strings.Contains(messenger.content, item.Source.URL) {
				t.Fatal("source backlink lost")
			}
			var delivery Delivery
			if err = s.DB.Where("kind = ?", "summary").First(&delivery).Error; err != nil {
				t.Fatal(err)
			}
			if err = s.QueueDetail(context.Background(), delivery.ID, item.ID, "oc_test", "om_summary"); err != nil {
				t.Fatal(err)
			}
			if _, err = s.DispatchOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if messenger.replies != 1 {
				t.Fatal("thread detail not sent")
			}
			var dto map[string]any
			_ = json.Unmarshal(raw, &dto)
			if _, exists := dto["feature_findings"]; exists {
				t.Fatal("raw data leaked into DTO")
			}
		})
	}
}
