package competitormonitor

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func snapshotRequest(t *testing.T) []byte {
	t.Helper()
	var body map[string]any
	_ = json.Unmarshal(fixture(t, "release-report.json"), &body)
	body["route_snapshot"] = map[string]any{
		"space_id": testMonitor().SpaceID,
		"business_routes": []any{map[string]any{
			"business_id": "33333333-3333-4333-8333-333333333333", "chat_id": "oc_snapshot",
			"taxonomy_keys": []string{"trading.derivatives"},
		}},
	}
	raw, _ := json.Marshal(body)
	return raw
}

func TestRouteSnapshotOverridesNacosAndSurvivesRetry(t *testing.T) {
	s, dir, messenger := testService(t)
	initial := s.Config()
	s.Config = func() Config { return initial }
	ctx := context.Background()
	var request map[string]any
	_ = json.Unmarshal(snapshotRequest(t), &request)
	snapshot := request["route_snapshot"].(map[string]any)
	delete(snapshot, "space_id")
	snapshot["frontend_url"] = "https://gate-codriver-test.gatexsecurity.com"
	snapshot["research_url"] = "https://gate-codriver.gatexsecurity.com/open/cosignal"
	raw, _ := json.Marshal(request)
	saved, duplicate, err := s.Accept(ctx, raw)
	if err != nil || duplicate {
		t.Fatal("request routing snapshot rejected", err)
	}
	var stored Report
	if err := json.Unmarshal([]byte(saved.Body), &stored); err != nil || stored.RouteSnapshot == nil || stored.RouteSnapshot.SpaceID != testMonitor().SpaceID {
		t.Fatal("server-authorized space was not frozen in the stored snapshot", err)
	}
	// Runtime route configuration can change or disappear after acceptance.
	c := s.Config()
	c.Monitors[0].BusinessRoutes = nil
	c.FrontendURL = "https://codrive.example.com"
	s.Config = func() Config { return c }
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	messenger.fail = true
	if _, err := s.DispatchOnce(ctx); err == nil {
		t.Fatal("expected simulated send failure")
	}
	var job Delivery
	s.DB.First(&job)
	if job.ChatID != "oc_snapshot" {
		t.Fatal("Nacos overrode the submitted snapshot", job.ChatID)
	}
	// An idempotent resubmission must not need live Owner/chat dependencies.
	dir.fail = true
	again, duplicate, err := s.Accept(ctx, raw)
	if err != nil || !duplicate || again.ID != saved.ID {
		t.Fatal("immutable retry depended on live configuration", err)
	}
	dir.fail = false
	messenger.fail = false
	s.DB.Model(&Delivery{}).Where("id=?", job.ID).Update("next_attempt_at", time.Now().UTC().Add(-time.Minute))
	if _, err := s.DispatchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var sent Delivery
	s.DB.First(&sent, "id=?", job.ID)
	if sent.State != "sent" || sent.ChatID != "oc_snapshot" || sent.Payload != job.Payload {
		t.Fatal("retry changed the frozen card or destination", sent)
	}
	if err := s.DB.AutoMigrate(&RequirementLink{}); err != nil {
		t.Fatal(err)
	}
	var ids []string
	_ = json.Unmarshal([]byte(sent.ItemIDs), &ids)
	if err := s.QueueDetail(ctx, sent.ID, ids[0], sent.ChatID, sent.MessageID); err != nil {
		t.Fatal(err)
	}
	var detail Delivery
	if err := s.DB.Where("kind = ?", "detail").First(&detail).Error; err != nil || !strings.Contains(detail.Payload, "https://gate-codriver.gatexsecurity.com/open/cosignal") {
		t.Fatal("queued detail is missing the current research action", err)
	}
	if !strings.Contains(detail.Payload, "https://gate-codriver-test.gatexsecurity.com/requirements/create?competitorDeliveryId="+sent.ID+`\u0026competitorItemId=`+ids[0]) {
		t.Fatal("queued detail is missing the configured requirement action", detail.Payload)
	}
	if _, err := s.DispatchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if messenger.content != detail.Payload {
		t.Fatal("delivery worker did not use the saved card")
	}
	if prefill, err := s.RequirementPrefill(ctx, RequirementReference{DeliveryID: sent.ID, ItemID: ids[0]}); err != nil || prefill.SpaceID != testMonitor().SpaceID || prefill.LeadBusinessID != "33333333-3333-4333-8333-333333333333" {
		t.Fatal("snapshot lost during prefill", prefill, err)
	}
	c.Monitors[0].SpaceID = "44444444-4444-4444-8444-444444444444"
	if _, _, err := s.Accept(ctx, raw); !errors.Is(err, ErrConflict) {
		t.Fatal("replay adopted the rebound monitor space", err)
	}
	if _, err := s.RequirementPrefill(ctx, RequirementReference{DeliveryID: sent.ID, ItemID: ids[0]}); !errors.Is(err, ErrForbidden) {
		t.Fatal("prefill escaped the original authorized space", err)
	}
}

func TestRouteSnapshotCannotCrossAuthorizedSpace(t *testing.T) {
	var body map[string]any
	_ = json.Unmarshal(snapshotRequest(t), &body)
	body["route_snapshot"].(map[string]any)["space_id"] = "44444444-4444-4444-8444-444444444444"
	raw, _ := json.Marshal(body)
	s, _, _ := testService(t)
	if _, _, err := s.Accept(context.Background(), raw); !errors.Is(err, ErrForbidden) {
		t.Fatal("snapshot escaped the monitor space", err)
	}
}

type snapshotDirectory struct {
	fakeDirectory
	allowed bool
	outage  bool
}

func (d *snapshotDirectory) CanRouteBusiness(context.Context, string, string) (bool, error) {
	if d.outage {
		return false, ErrUnavailable
	}
	return d.allowed, nil
}

type snapshotMessenger struct {
	fakeMessenger
	allowed bool
	outage  bool
}

func (m *snapshotMessenger) CanNotifyChat(context.Context, string) (bool, error) {
	if m.outage {
		return false, ErrUnavailable
	}
	return m.allowed, nil
}

func TestRouteSnapshotValidatesTargetsBeforePersisting(t *testing.T) {
	for _, tc := range []struct {
		name           string
		business, chat bool
		outage         bool
		want           error
	}{
		{"business outside space", false, true, false, ErrForbidden},
		{"bot outside group", true, false, false, ErrForbidden},
		{"directory unavailable", true, true, true, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := testService(t)
			s.Directory = &snapshotDirectory{allowed: tc.business, outage: tc.outage}
			s.Messenger = &snapshotMessenger{allowed: tc.chat}
			if _, _, err := s.Accept(context.Background(), snapshotRequest(t)); !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
			var count int64
			s.DB.Model(&StoredReport{}).Count(&count)
			if count != 0 {
				t.Fatal("invalid route was persisted")
			}
		})
	}
}

func TestFullRouteSnapshotValidatesOnlyBusinessesInThisReport(t *testing.T) {
	for _, baseline := range []bool{false, true} {
		s, _, messenger := testService(t)
		s.Messenger = fallbackTestMessenger{messenger} // rejects oc_fallback
		var r Report
		if err := json.Unmarshal(snapshotRequest(t), &r); err != nil {
			t.Fatal(err)
		}
		r.RouteSnapshot.BusinessRoutes = append(r.RouteSnapshot.BusinessRoutes, SnapshotRoute{
			BusinessID: secondBusiness, ChatID: "oc_fallback", TaxonomyKeys: []string{"trading.options"},
		})
		want := 1
		if baseline {
			r.RunState, r.Items = "baseline_established", []Item{}
			s.Directory = &snapshotDirectory{outage: true}
			want = 0
		}
		acceptRouted(t, s, r)
		_, err := s.DispatchOnce(context.Background())
		if err != nil || messenger.sends != want {
			t.Fatalf("baseline %t: sends %d, want %d, err %v", baseline, messenger.sends, want, err)
		}
	}
}

func TestEmptySnapshotUsesOnlyExplicitServerFallback(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		s, dir, messenger := testService(t)
		c := s.Config()
		if fallback {
			c.Monitors[0].FallbackRoutes = []FallbackRoute{{
				TaxonomyKeys: []string{"trading.derivatives"}, ChatID: "oc_fallback", LarkUserKey: "hankin-be",
			}}
		}
		c.Monitors[0].ChatID = "oc_legacy_default"
		s.Config = func() Config { return c }
		s.Directory = &fallbackTestDirectory{fakeDirectory: dir}
		r := routedReport(t, "trading.derivatives")
		r.RouteSnapshot = &RouteSnapshot{SpaceID: testMonitor().SpaceID, BusinessRoutes: []SnapshotRoute{}}
		acceptRouted(t, s, r)
		var jobs []Delivery
		if err := s.DB.Find(&jobs).Error; err != nil {
			t.Fatal(err)
		}
		if !fallback {
			if len(jobs) != 0 {
				t.Fatal("empty snapshot used legacy route", jobs)
			}
			continue
		}
		if len(jobs) != 1 || jobs[0].ChatID != "oc_fallback" {
			t.Fatal("expected server-configured fallback", jobs)
		}
		_, err := s.DispatchOnce(context.Background())
		if err != nil || messenger.sends != 1 {
			t.Fatal(err, messenger.sends)
		}
	}
}

func TestRouteSnapshotChangedForSameRunConflicts(t *testing.T) {
	s, _, _ := testService(t)
	ctx := context.Background()
	raw := snapshotRequest(t)
	if _, _, err := s.Accept(ctx, raw); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	body["route_snapshot"].(map[string]any)["business_routes"].([]any)[0].(map[string]any)["chat_id"] = "oc_changed"
	changed, _ := json.Marshal(body)
	if _, _, err := s.Accept(ctx, changed); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestNewReportWithoutSnapshotOrLegacyRoutesFails(t *testing.T) {
	s, _, _ := testService(t)
	c := s.Config()
	c.Monitors[0].BusinessRoutes = nil
	s.Config = func() Config { return c }
	if _, _, err := s.Accept(context.Background(), fixture(t, "release-report.json")); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestSnapshotBusinessLookupUsesActiveExactSpaceBinding(t *testing.T) {
	s, _, _ := testService(t)
	for _, sql := range []string{
		`CREATE TABLE business (id TEXT PRIMARY KEY, status TEXT, deleted_at TIMESTAMP)`,
		`CREATE TABLE space_business (space_id TEXT, business_id TEXT, deleted_at TIMESTAMP)`,
		`INSERT INTO business VALUES ('active','ACTIVE',NULL),('inactive','INACTIVE',NULL),('deleted','ACTIVE','2026-11-26')`,
		`INSERT INTO space_business VALUES ('allowed','active',NULL),('allowed','inactive',NULL),('allowed','deleted',NULL),('removed','active','2026-11-26')`,
	} {
		if err := s.DB.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	d := SQLDirectory{DB: s.DB}
	for _, tc := range []struct {
		space, business string
		allowed         bool
	}{
		{"allowed", "active", true}, {"foreign", "active", false}, {"removed", "active", false},
		{"allowed", "inactive", false}, {"allowed", "deleted", false}, {"allowed", "missing", false},
	} {
		allowed, err := d.CanRouteBusiness(context.Background(), tc.space, tc.business)
		if err != nil || allowed != tc.allowed {
			t.Fatal(tc, allowed, err)
		}
	}
}

func TestRouteSnapshotSplitsBusinessesWithoutNacosRoutes(t *testing.T) {
	s, _, _ := testService(t)
	s.Directory = &businessDirectory{}
	c := s.Config()
	c.Monitors[0].BusinessRoutes = nil
	s.Config = func() Config { return c }
	r := routedReport(t, "trading.derivatives", "trading.options", "trading.spot")
	r.RouteSnapshot = &RouteSnapshot{SpaceID: testMonitor().SpaceID, BusinessRoutes: []SnapshotRoute{
		{BusinessID: testMonitor().BusinessRoutes[0].BusinessID, ChatID: "oc_derivatives", TaxonomyKeys: []string{"trading.derivatives", "trading.spot"}},
		{BusinessID: secondBusiness, ChatID: "oc_options", TaxonomyKeys: []string{"trading.options"}},
	}}
	acceptRouted(t, s, r)
	for n := 0; n < 2; n++ {
		if _, err := s.DispatchOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var jobs []Delivery
	s.DB.Find(&jobs)
	if len(jobs) != 2 {
		t.Fatal(jobs)
	}
	for _, job := range jobs {
		var ids []string
		_ = json.Unmarshal([]byte(job.ItemIDs), &ids)
		if job.State != "sent" || (job.ChatID == "oc_derivatives" && len(ids) != 2) || (job.ChatID == "oc_options" && len(ids) != 1) {
			t.Fatal(job)
		}
		if job.ChatID != "oc_derivatives" && job.ChatID != "oc_options" {
			t.Fatal("snapshot destination was ignored", job)
		}
	}
}

func TestReportSharedAllowedHostsAndLegacyOverride(t *testing.T) {
	s, _, _ := testService(t)
	c := s.Config()
	c.AllowedHosts = []string{"example.com"}
	c.Monitors[0].AllowedHosts = nil
	s.Config = func() Config { return c }
	ctx := context.Background()

	if _, _, err := s.Accept(ctx, snapshotRequest(t)); err != nil {
		t.Fatal("report should use shared allowed hosts", err)
	}

	c.Monitors[0].AllowedHosts = []string{"other.example.com"}
	if _, _, err := s.Accept(ctx, snapshotRequest(t)); !errors.Is(err, ErrInvalid) {
		t.Fatal("shared list must not widen an existing monitor's allowlist", err)
	}

	c.AllowedHosts = []string{"*.example.com"}
	if err := c.Validate(); err == nil {
		t.Fatal("shared list must reject wildcards")
	}
}

func TestSharedMonitorSendsDifferentCompetitorsToSameBusinessChat(t *testing.T) {
	s, _, _ := testService(t)
	c := s.Config()
	c.MonitorID = testMonitor().ID
	c.SpaceID = testMonitor().SpaceID
	c.AllowedHosts = testMonitor().AllowedHosts
	c.Monitors = nil
	s.Config = func() Config { return c }

	ctx := context.Background()
	for _, competitor := range []string{"gate", "binance"} {
		var body map[string]any
		if err := json.Unmarshal(snapshotRequest(t), &body); err != nil {
			t.Fatal(err)
		}
		body["competitor_id"] = competitor
		body["run_id"] = competitor + "-run-1"
		delete(body["route_snapshot"].(map[string]any), "space_id")
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		if _, duplicate, err := s.Accept(ctx, raw); err != nil || duplicate {
			t.Fatalf("%s was not accepted as a new report: %v", competitor, err)
		}
	}
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if sent, err := s.DispatchOnce(ctx); !sent || err != nil {
			t.Fatalf("dispatch %d: sent=%v err=%v", i, sent, err)
		}
	}
	var count int64
	if err := s.DB.Model(&Delivery{}).Where("chat_id = ? AND state = ?", "oc_snapshot", "sent").Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("expected both competitors in the same group, got %d: %v", count, err)
	}
}
