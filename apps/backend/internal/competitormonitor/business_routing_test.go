package competitormonitor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const secondBusiness = "44444444-4444-4444-8444-444444444444"

type businessDirectory struct{ fakeDirectory }

func (d *businessDirectory) Resolve(_ context.Context, m Monitor, key string) (Routing, error) {
	route, _ := m.routeForTaxonomy(key)
	return Routing{BusinessID: route.BusinessID, Owners: []Owner{{LarkUserID: "user_" + strings.ReplaceAll(key, ".", "_")}}}, nil
}

type businessMessenger struct {
	fakeMessenger
	chats []string
}

func (m *businessMessenger) SendMessageWithUUID(ctx context.Context, chat, kind, typ, content, id string) (string, error) {
	m.chats = append(m.chats, chat)
	return m.fakeMessenger.SendMessageWithUUID(ctx, chat, kind, typ, content, id)
}

// The Agent request does not carry business IDs or chat IDs.
func businessRoutingConfig(t *testing.T, s *Service, chats map[string]string) Config {
	t.Helper()
	c := s.Config()
	m := c.Monitors[0]
	m.ChatID = "oc_old_summary"
	first := testMonitor().BusinessRoutes[0].BusinessID
	m.BusinessRoutes = []BusinessRoute{
		{BusinessID: first, ChatID: chats[first], TaxonomyKeys: []string{"trading.derivatives", "trading.spot"}},
		{BusinessID: secondBusiness, ChatID: chats[secondBusiness], TaxonomyKeys: []string{"trading.options"}},
	}
	for id, chat := range chats {
		if id != first && id != secondBusiness {
			m.BusinessRoutes = append(m.BusinessRoutes, BusinessRoute{BusinessID: id, ChatID: chat, TaxonomyKeys: []string{"growth.activities"}})
		}
	}
	c.Monitors = []Monitor{m}
	s.Config = func() Config { return c }
	return c
}

func routedReport(t *testing.T, keys ...string) Report {
	t.Helper()
	var r Report
	_ = json.Unmarshal(fixture(t, "release-report.json"), &r)
	base := r.Items[0]
	r.Items = nil
	for n, key := range keys {
		i := base
		i.ID = fmt.Sprintf("%064x", n+1)
		i.Taxonomy = &keys[n]
		i.Summary = "only-summary-" + key
		i.Unknowns = []string{"only-unknown-" + key}
		r.Items = append(r.Items, i)
	}
	return r
}

func acceptRouted(t *testing.T, s *Service, r Report) {
	t.Helper()
	raw, _ := json.Marshal(r)
	if _, _, err := s.Accept(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestBusinessRoutingSeparatesCardsAndThreadActions(t *testing.T) {
	s, _, _ := testService(t)
	s.Directory = &businessDirectory{}
	messenger := &businessMessenger{}
	s.Messenger = messenger
	if err := s.DB.AutoMigrate(&RequirementLink{}); err != nil {
		t.Fatal(err)
	}
	firstBusiness := testMonitor().BusinessRoutes[0].BusinessID
	businessRoutingConfig(t, s, map[string]string{firstBusiness: "oc_derivatives", secondBusiness: "oc_options"})
	r := routedReport(t, "trading.derivatives", "trading.options", "trading.spot")
	acceptRouted(t, s, r)
	var jobs []Delivery
	s.DB.Where("kind='summary'").Find(&jobs)
	if len(jobs) != 2 {
		t.Fatalf("want one card per business, got %d: %+v", len(jobs), jobs)
	}
	for range jobs {
		if _, err := s.DispatchOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	s.DB.Where("kind='summary'").Find(&jobs)
	for _, job := range jobs {
		var ids []string
		_ = json.Unmarshal([]byte(job.ItemIDs), &ids)
		wantCount, own, foreign := 2, "trading.derivatives", "trading.options"
		if job.ChatID == "oc_options" {
			wantCount, own, foreign = 1, "trading.options", "trading.derivatives"
		} else if job.ChatID != "oc_derivatives" {
			t.Fatal("sent to the legacy summary chat", job.ChatID)
		}
		if len(ids) != wantCount || !strings.Contains(job.Payload, "only-summary-"+own) || strings.Contains(job.Payload, "only-summary-"+foreign) || strings.Contains(job.Payload, "only-unknown-"+foreign) || strings.Contains(job.Payload, "ou_"+strings.ReplaceAll(foreign, ".", "_")) || strings.Contains(job.Payload, "/3") {
			t.Fatal("card leaks another business or report-wide count", job)
		}
		for n := 0; n < 2; n++ {
			if err := s.QueueDetail(context.Background(), job.ID, ids[0], job.ChatID, job.MessageID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.RequirementPrefill(context.Background(), RequirementReference{DeliveryID: job.ID, ItemID: ids[0]}); err != nil {
			t.Fatal("business-group requirement prefill rejected", err)
		}
	}
	if len(messenger.chats) != 2 || messenger.chats[0] == "oc_old_summary" || messenger.chats[1] == "oc_old_summary" {
		t.Fatal("wrong outbound recipients", messenger.chats)
	}
	for range jobs {
		if _, err := s.DispatchOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if messenger.replies != 2 {
		t.Fatal("duplicate clicks produced extra replies", messenger.replies)
	}
	var details int64
	s.DB.Model(&Delivery{}).Where("kind='detail'").Count(&details)
	if details != 2 {
		t.Fatal(details)
	}
}

func TestBusinessRoutingKeepsBusinessesSeparateEvenInSameChat(t *testing.T) {
	s, _, _ := testService(t)
	businessRoutingConfig(t, s, map[string]string{testMonitor().BusinessRoutes[0].BusinessID: "oc_shared", secondBusiness: "oc_shared"})
	acceptRouted(t, s, routedReport(t, "trading.derivatives", "trading.options"))
	var jobs []Delivery
	s.DB.Where("kind='summary'").Find(&jobs)
	if len(jobs) != 2 || jobs[0].ChatID != "oc_shared" || jobs[1].ChatID != "oc_shared" {
		t.Fatal("businesses were merged or sent to the summary chat", jobs)
	}
}

func TestBusinessRoutingNeverFallsBackForUnmappedTaxonomy(t *testing.T) {
	s, _, _ := testService(t)
	businessRoutingConfig(t, s, map[string]string{testMonitor().BusinessRoutes[0].BusinessID: "oc_derivatives", secondBusiness: "oc_options"})
	r := routedReport(t, "trading.derivatives", "growth.activities")
	acceptRouted(t, s, r)
	var jobs []Delivery
	s.DB.Where("kind='summary'").Find(&jobs)
	if len(jobs) != 1 || jobs[0].ChatID != "oc_derivatives" || strings.Contains(jobs[0].ItemIDs, r.Items[1].ID) {
		t.Fatal("unmapped entry was sent or routed content lost", jobs)
	}
}

func TestBusinessRoutingRejectsMissingGroupConfiguration(t *testing.T) {
	s, _, _ := testService(t)
	c := businessRoutingConfig(t, s, map[string]string{secondBusiness: "oc_options"})
	if err := c.Validate(); err == nil {
		t.Fatal("enabled binding without a business chat was accepted")
	}
}

func TestBusinessRoutingConfigurationValidation(t *testing.T) {
	for _, tc := range []struct {
		name, id, chat string
	}{
		{name: "bad business UUID", id: "not-a-business", chat: "oc_test"},
		{name: "not a chat ID", id: secondBusiness, chat: "ou_user"},
		{name: "empty chat ID", id: secondBusiness, chat: ""},
		{name: "whitespace", id: secondBusiness, chat: "oc_test "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := testService(t)
			c := businessRoutingConfig(t, s, map[string]string{testMonitor().BusinessRoutes[0].BusinessID: "oc_derivatives", secondBusiness: "oc_options", tc.id: tc.chat})
			if err := c.Validate(); err == nil {
				t.Fatal("invalid group binding accepted")
			}
		})
	}
}

func TestBusinessRoutingSplitAndCrossRunDedup(t *testing.T) {
	s, _, _ := testService(t)
	businessRoutingConfig(t, s, map[string]string{testMonitor().BusinessRoutes[0].BusinessID: "oc_derivatives", secondBusiness: "oc_options"})
	keys := []string{"trading.options"}
	for n := 0; n < 11; n++ {
		keys = append(keys, "trading.derivatives")
	}
	r := routedReport(t, keys...)
	acceptRouted(t, s, r)
	for n := 0; n < 3; n++ {
		if _, err := s.DispatchOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var jobs []Delivery
	s.DB.Where("kind='summary'").Order("created_at,id").Find(&jobs)
	if len(jobs) != 3 {
		t.Fatal("expected 1 options + 10/1 derivatives", jobs)
	}
	for _, job := range jobs {
		title, _ := cardParts(t, job.Payload)
		if job.ChatID == "oc_derivatives" && !strings.Contains(title, "/11") {
			t.Fatal("split count includes the options entry", title)
		}
	}
	r.RunID += "-next"
	acceptRouted(t, s, r)
	var count int64
	s.DB.Model(&Delivery{}).Where("kind='summary'").Count(&count)
	if count != 3 {
		t.Fatal("cross-run retry produced duplicate group deliveries", count)
	}
}

func TestBusinessRoutingDoesNotSendFrozenPayloadAfterRouteChanges(t *testing.T) {
	s, _, messenger := testService(t)
	id := testMonitor().BusinessRoutes[0].BusinessID
	businessRoutingConfig(t, s, map[string]string{id: "oc_derivatives", secondBusiness: "oc_options"})
	acceptRouted(t, s, routedReport(t, "trading.derivatives"))
	s.DB.Model(&Delivery{}).Where("kind='summary'").Update("payload", `{"frozen":true}`)
	businessRoutingConfig(t, s, map[string]string{id: "oc_changed", secondBusiness: "oc_options"})
	if _, err := s.DispatchOnce(context.Background()); err == nil || messenger.sends != 0 {
		t.Fatal("stale delivery escaped to the old chat", err, messenger.sends)
	}
}
