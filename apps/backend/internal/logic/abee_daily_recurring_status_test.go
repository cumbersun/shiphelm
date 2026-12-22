package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

func recurringDailyQCConfig() config.LarkAbeeConf {
	c := rollingQCConfig()
	c.TodoDebugWindowStart = "2026-10-26T10:25:00+08:00"
	c.TodoDebugWindowEnd = "2026-10-28T23:30:00+08:00"
	c.TodoTaskDebugDispatchEnd = "2026-10-29T00:00:00+08:00"
	c.DailySummaryDebugEnabled = true
	c.DailySummarySendTime = "00:00"
	c.DailySummaryTodoStatusEnabled = true
	c.DailySummaryDebugAllAutoChatsEnabled = true
	c.DailySummaryDebugRunID = c.TodoDebugRunID + "-daily"
	c.DailySummaryDebugChatIDs = []string{"oc_one"}
	c.DailySummaryDebugIntervalMinutes = 5
	c.DailySummaryDebugWindowMinutes = 5
	c.DailySummaryDebugWindowStart = "2026-10-28T01:15:00+08:00"
	c.DailySummaryDebugWindowEnd = "2026-10-28T23:30:00+08:00"
	return c
}

func TestAbeeDailyRecurringStatusRequiresBoundedCampaignAndPinnedGroups(t *testing.T) {
	c := recurringDailyQCConfig()
	start, end, until, err := validateAbeeDailyRecurringStatus("test", c)
	if err != nil || !end.Before(until) || start.Format(time.RFC3339) != c.DailySummaryDebugWindowStart || until.Format(time.RFC3339) != c.TodoTaskDebugDispatchEnd {
		t.Fatalf("valid five-minute campaign rejected: %v", err)
	}
	for _, mutate := range []func(*config.LarkAbeeConf){
		func(c *config.LarkAbeeConf) { c.DailySummaryEnabled = true },
		func(c *config.LarkAbeeConf) { c.DailySummaryOrdinaryEnabled = true },
		func(c *config.LarkAbeeConf) { c.DailySummaryDebugChatIDs = nil },
		func(c *config.LarkAbeeConf) { c.DailySummaryDebugChatIDs = []string{"oc_foreign"} },
		func(c *config.LarkAbeeConf) { c.DailySummaryDebugRunID = "foreign-daily" },
		func(c *config.LarkAbeeConf) { c.DailySummaryDebugIntervalMinutes = 10 },
		func(c *config.LarkAbeeConf) { c.DailySummarySendTime = "" },
		func(c *config.LarkAbeeConf) { c.TodoTaskDebugDispatchEnd = "" },
		func(c *config.LarkAbeeConf) { c.DailySummaryDebugWindowEnd = "2026-10-29T00:00:00+08:00" },
		func(c *config.LarkAbeeConf) { c.TodoDebugRollingEnabled = false },
	} {
		bad := c
		mutate(&bad)
		if _, _, _, err := validateAbeeDailyRecurringStatus("test", bad); err == nil {
			t.Fatalf("unsafe campaign accepted: %+v", bad)
		}
	}
	for _, env := range []string{"prod", "staging", "pre"} {
		if _, _, _, err := validateAbeeDailyRecurringStatus(env, c); err == nil {
			t.Fatalf("quick schedule leaked to %s", env)
		}
	}
}

func TestAbeeDailyRecurringCampaignEnqueuesOnceAndStopsClaimsAtCutoff(t *testing.T) {
	start := time.Date(2026, 10, 28, 1, 20, 0, 0, abeeDailyZone)
	jobs := &dailyProcessorJobsFake{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: jobs, threads: &dailyProcessorThreadsFake{eligible: []string{"oc_bound"}}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bound"}}}, debugAllAuto: true, debugChatIDs: []string{"oc_bound"}, debugRun: &AbeeDailyDebugRun{Environment: "test", ChatName: "auto_requirement_chats", RunID: "qc-daily"}, debugInterval: 5 * time.Minute, debugWindow: 5 * time.Minute, queuedDebug: true, debugCampaignStart: start, debugCampaignEnd: start.Add(10 * time.Minute), debugStopAt: start.Add(40 * time.Minute)}
	p.tick(context.Background(), start.Add(-time.Minute))
	if len(jobs.enqueued) != 0 {
		t.Fatal("pre-campaign window enqueued")
	}
	p.tick(context.Background(), start.Add(5*time.Minute))
	p.tick(context.Background(), start.Add(6*time.Minute))
	p.tick(context.Background(), start.Add(10*time.Minute))
	p.tick(context.Background(), start.Add(15*time.Minute))
	if len(jobs.enqueued) != 2 || jobs.enqueued[0].DebugRunID != "qc-daily-20261028-0120" || jobs.enqueued[1].DebugRunID != "qc-daily-20261028-0125" {
		t.Fatalf("unstable or out-of-bounds windows: %+v", jobs.enqueued)
	}
	claims := len(jobs.claimedPref)
	p.tick(context.Background(), p.debugStopAt)
	if len(jobs.claimedPref) != claims {
		t.Fatal("publication cutoff continued claiming")
	}
}

func (f *dailyProcessorJobsFake) ClaimRecurringDebugPrefix(ctx context.Context, prefix string, limit, leaseSeconds int) ([]repo.AbeeDailySummaryJob, error) {
	return f.ClaimDebugPrefix(ctx, prefix, limit, leaseSeconds)
}

func TestAbeeDailyRecurringSchedulerDoesNotWaitForModelClaims(t *testing.T) {
	start := time.Date(2026, 10, 28, 1, 20, 0, 0, abeeDailyZone)
	jobs := &dailyProcessorJobsFake{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: jobs, threads: &dailyProcessorThreadsFake{eligible: []string{"oc_bound"}}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bound"}}}, debugAllAuto: true, debugChatIDs: []string{"oc_bound"}, debugRun: &AbeeDailyDebugRun{Environment: "test", ChatName: "auto_requirement_chats", RunID: "qc-daily"}, debugInterval: 5 * time.Minute, debugWindow: 5 * time.Minute, queuedDebug: true, debugCampaignStart: start, debugCampaignEnd: start.Add(time.Hour), debugStopAt: start.Add(2 * time.Hour), debugScheduleOnly: true}
	p.tick(context.Background(), start.Add(5*time.Minute))
	p.tick(context.Background(), start.Add(10*time.Minute))
	if len(jobs.enqueued) != 2 || len(jobs.claimedPref) != 0 {
		t.Fatalf("scheduler entered blocking model path: windows=%d claims=%v", len(jobs.enqueued), jobs.claimedPref)
	}
}
