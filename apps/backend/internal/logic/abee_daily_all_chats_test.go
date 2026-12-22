package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestDailyAllChatsRequiresTestBoundedRecurringOptIn(t *testing.T) {
	c := recurringDailyQCConfig()
	c.AppID = "app"
	c.DailySummaryOrdinaryEnabled = true
	c.DailySummaryDebugAllChatsEnabled = true
	c.DailySummaryDebugAllChatsStart = "2026-10-28T02:00:00+08:00"
	c.DailySummaryOrdinaryTestChatIDs = []string{"oc_plain"}
	c.TodoDebugChatIDs = append(c.TodoDebugChatIDs, "oc_plain")
	if _, _, _, e := validateAbeeDailyRecurringStatus("test", c); e != nil {
		t.Fatal(e)
	}
	if _, e := validateAbeeOrdinaryPublicationConfig("test", c); e != nil {
		t.Fatal(e)
	}
	for _, env := range []string{"prod", "staging"} {
		if _, _, _, e := validateAbeeDailyRecurringStatus(env, c); e == nil {
			t.Fatal("all chats leaked environment")
		}
	}
	for _, start := range []string{"", "2026-10-28T00:00:00+08:00", "2026-10-29T00:00:00+08:00", "2026-10-28T02:01:00+08:00"} {
		bad := c
		bad.DailySummaryDebugAllChatsStart = start
		if _, _, _, e := validateAbeeDailyRecurringStatus("test", bad); e == nil {
			t.Fatalf("invalid expansion start accepted: %q", start)
		}
	}
}

func TestDailyAllRequirementStoresUseExistingValidatedOptIn(t *testing.T) {
	c := recurringDailyQCConfig()
	c.AppID = "app"
	c.DailySummaryOrdinaryEnabled = true
	c.DailySummaryDebugAllChatsEnabled = true
	c.DailySummaryDebugAllChatsStart = "2026-10-28T02:00:00+08:00"
	c.DailySummaryOrdinaryTestChatIDs = []string{"oc_plain"}
	c.TodoDebugChatIDs = append(c.TodoDebugChatIDs, "oc_plain")
	stores, err := newAbeeDailyAllRequirementDebugStores(&gorm.DB{}, "test", c)
	if err != nil || stores == nil || stores.Jobs == nil || stores.Threads == nil || stores.Delivery == nil || stores.Messages == nil {
		t.Fatalf("validated store set unavailable: %v", err)
	}
	for _, env := range []string{"prod", "staging"} {
		if _, err := newAbeeDailyAllRequirementDebugStores(&gorm.DB{}, env, c); err == nil {
			t.Fatal("all-requirement stores escaped test")
		}
	}
	bad := c
	bad.DailySummaryCollectEnabled = true
	if _, err := newAbeeDailyAllRequirementDebugStores(&gorm.DB{}, "test", bad); err == nil {
		t.Fatal("debug silently enabled formal collection")
	}
	c.DailySummaryDebugAllChatsEnabled = false
	if stores, err := newAbeeDailyAllRequirementDebugStores(&gorm.DB{}, "test", c); err != nil || stores != nil {
		t.Fatal("default behavior expanded without opt-in")
	}
}
func TestDailyAllChatsExpansionKeepsHistoricScope(t *testing.T) {
	start := time.Date(2026, 10, 28, 2, 0, 0, 0, abeeDailyZone)
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", debugAllChats: true, debugAllChatsStart: start, debugChatIDs: []string{"oc_original"}, debugCampaignStart: start.Add(-time.Hour), debugCampaignEnd: start.Add(time.Hour)}
	for _, tc := range []struct {
		chat string
		at   time.Time
		want bool
	}{{"oc_new", start, false}, {"oc_new", start.Add(10 * time.Minute), true}, {"oc_original", start, true}} {
		j := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", RunKind: "debug", ChatID: tc.chat, WindowStart: tc.at.Add(-10 * time.Minute), WindowEnd: tc.at}
		if got := p.recurringJobAllowed(j); got != tc.want {
			t.Fatalf("expansion scope %+v got %t", tc, got)
		}
	}
	before := p.recurringTargetChats(start.Add(-10 * time.Minute))
	after := p.recurringTargetChats(start)
	if len(before) != 1 || before[0] != "oc_original" || len(after) != 0 {
		t.Fatal("all expansion backfilled unapproved history")
	}
}
func TestDailyAllChatsOrdinaryDiscoveryAddsNewGroupsOnlyOnce(t *testing.T) {
	started := map[string]bool{}
	var got []string
	launch := func(chat string) { got = append(got, chat) }
	rows := []repo.AbeeDailyChatCandidate{{ChatID: "oc_plain", Scope: "unbound", Generation: 1, JoinedAt: time.Now()}, {ChatID: "oc_bound", Scope: "auto_requirement", Generation: 1, JoinedAt: time.Now()}, {ChatID: "oc_other", Scope: "other_binding", Generation: 1, JoinedAt: time.Now()}}
	if e := startDiscoveredAbeeOrdinaryGroups(context.Background(), rows, false, started, launch); e == nil || len(got) != 0 {
		t.Fatal("stale inventory expanded scope")
	}
	if e := startDiscoveredAbeeOrdinaryGroups(context.Background(), rows, true, started, launch); e != nil {
		t.Fatal(e)
	}
	rows = append(rows, repo.AbeeDailyChatCandidate{ChatID: "oc_new", Scope: "unbound", Generation: 1, JoinedAt: time.Now()})
	if e := startDiscoveredAbeeOrdinaryGroups(context.Background(), rows, true, started, launch); e != nil {
		t.Fatal(e)
	}
	if len(got) != 2 || got[0] != "oc_plain" || got[1] != "oc_new" {
		t.Fatal(got)
	}
}
