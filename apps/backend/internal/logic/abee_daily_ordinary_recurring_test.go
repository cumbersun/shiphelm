package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

func TestAbeeOrdinaryRecurringConfigurationKeepsOriginalCampaignAndDisjointGroups(t *testing.T) {
	c := recurringDailyQCConfig()
	c.AppID = "app"
	c.DailySummaryOrdinaryEnabled = true
	c.TodoDebugChatIDs = append(c.TodoDebugChatIDs, "oc_plain")
	c.DailySummaryOrdinaryTestChatIDs = []string{"oc_plain"}
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err != nil {
		t.Fatalf("bounded ordinary recurring schedule rejected: %v", err)
	}
	if _, _, _, err := validateAbeeDailyRecurringStatus("test", c); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]string{{"oc_foreign"}, {"oc_plain", "oc_plain"}, nil} {
		bad := c
		bad.DailySummaryOrdinaryTestChatIDs = ids
		if _, err := validateAbeeOrdinaryPublicationConfig("test", bad); err == nil {
			t.Fatal("unscoped ordinary recurring groups accepted")
		}
	}
	for _, env := range []string{"prod", "staging"} {
		if _, err := validateAbeeOrdinaryPublicationConfig(env, c); err == nil {
			t.Fatal("test recurring mode leaked environment")
		}
	}
	c.DailySummaryOrdinaryTestChatIDs = c.DailySummaryDebugChatIDs
	if _, err := validateAbeeOrdinaryPublicationConfig("test", c); err == nil {
		t.Fatal("ordinary and auto scope overlap accepted")
	}
}

func TestAbeeOrdinaryRecurringSchedulerKeepsTickingWithoutModelClaims(t *testing.T) {
	start := time.Date(2026, 10, 28, 4, 30, 0, 0, abeeDailyZone)
	c := recurringDailyQCConfig()
	candidate := repo.AbeeDailyChatCandidate{ChatID: "oc_target", Scope: "unbound", Generation: 1, JoinedAt: start.Add(-time.Hour)}
	rt, store := ordinaryRuntimeFixture([]repo.AbeeDailyChatCandidate{candidate}, c)
	rt.processor.debugScheduleOnly = true
	rt.processor.debugCampaignStart = start
	rt.processor.debugCampaignEnd = start.Add(15 * time.Minute)
	rt.processor.debugStopAt = start.Add(time.Hour)
	for _, elapsed := range []time.Duration{5 * time.Minute, 6 * time.Minute, 10 * time.Minute} {
		if err := rt.tick(context.Background(), start.Add(elapsed)); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.debug) != 2 || store.claims != 0 || store.debug[0].DebugRunID != c.DailySummaryDebugRunID+"-20261028-0430" || store.debug[1].DebugRunID != c.DailySummaryDebugRunID+"-20261028-0435" {
		t.Fatalf("ordinary scheduler blocked or duplicated windows: %+v claims=%d", store.debug, store.claims)
	}
	if err := rt.tick(context.Background(), rt.processor.debugStopAt); err != nil || len(store.debug) != 2 {
		t.Fatal("expiry kept scheduling")
	}
}

func TestAbeeOrdinaryRecurringCatchesMissedWindowsAfterRestart(t *testing.T) {
	start := time.Date(2026, 10, 28, 4, 30, 0, 0, abeeDailyZone)
	c := recurringDailyQCConfig()
	rt, store := ordinaryRuntimeFixture([]repo.AbeeDailyChatCandidate{{ChatID: "oc_target", Scope: "unbound", Generation: 1, JoinedAt: start.Add(-time.Hour)}}, c)
	rt.processor.debugScheduleOnly = true
	rt.processor.debugCampaignStart = start
	rt.processor.debugCampaignEnd = start.Add(time.Hour)
	rt.processor.debugStopAt = start.Add(2 * time.Hour)
	if err := rt.tick(context.Background(), start.Add(15*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Latest work is attempted first. The real repository deduplicates the
	// later replay of that same window; this spy records enqueue attempts.
	windows := map[int64]bool{}
	for _, job := range store.debug {
		windows[job.WindowStart.Unix()] = true
	}
	if len(windows) != 3 || !windows[start.Unix()] || !windows[start.Add(5*time.Minute).Unix()] || !windows[start.Add(10*time.Minute).Unix()] || !store.debug[0].WindowEnd.Equal(start.Add(15*time.Minute)) {
		t.Fatalf("restart skipped closed windows: %+v", store.debug)
	}
}
