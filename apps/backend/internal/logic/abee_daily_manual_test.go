package logic

import (
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

func manualTestConfig() config.LarkAbeeConf {
	return config.LarkAbeeConf{
		DailySummaryDebugEnabled: true, DailySummaryDebugRunID: "req5237-qc",
		DailySummaryDebugChatName: "【日报E2E-可删】需求群", DailySummaryDebugIntervalMinutes: 5,
		DailySummaryDebugWindowMinutes: 5, DailySummaryManualTriggerEnabled: true,
		DailySummaryTestChatID:            "oc_target",
		DailySummaryManualTriggerUserKeys: []string{"qc-user"},
	}
}

func TestManualAbeeDailyRunIsImmediateAndIdempotent(t *testing.T) {
	conf := manualTestConfig()
	now := time.Date(2026, 10, 12, 12, 34, 25, 0, abeeDailyZone)
	run, prefix, err := BuildAbeeDailyManualDebugRun(now, "test", conf, "", "")
	if err != nil || run.WindowEnd != now || run.WindowStart != now.Add(-5*time.Minute) || run.ChatName != conf.DailySummaryDebugChatName {
		t.Fatalf("run=%+v prefix=%q err=%v", run, prefix, err)
	}
	other, _, err := BuildAbeeDailyManualDebugRun(now.Add(15*time.Second), "test", conf, "", "")
	if err != nil || other.RunID != run.RunID || prefix == conf.DailySummaryDebugRunID {
		t.Fatalf("same-minute retry must not enqueue a second run: first=%q second=%q prefix=%q err=%v", run.RunID, other.RunID, prefix, err)
	}
	if _, _, err := BuildAbeeDailyManualDebugRun(now, "prod", conf, "", ""); err == nil {
		t.Fatal("production manual trigger accepted")
	}
	conf.DailySummaryManualTriggerEnabled = false
	if _, _, err := BuildAbeeDailyManualDebugRun(now, "test", conf, "", ""); err == nil {
		t.Fatal("disabled manual trigger accepted")
	}
}

func TestManualAbeeDailyRunRejectsUnsafeWindowsAndSettings(t *testing.T) {
	conf := manualTestConfig()
	now := time.Date(2026, 10, 12, 12, 34, 25, 0, abeeDailyZone)
	validStart := now.Add(-10 * time.Minute).Format(time.RFC3339)
	validEnd := now.Format(time.RFC3339)
	if _, _, err := BuildAbeeDailyManualDebugRun(now, "test", conf, validStart, validEnd); err != nil {
		t.Fatal(err)
	}
	for name, bounds := range map[string][2]string{
		"partial": {validStart, ""}, "future": {validStart, now.Add(time.Minute).Format(time.RFC3339)},
		"reversed": {validEnd, validStart}, "too long": {now.Add(-25 * time.Hour).Format(time.RFC3339), validEnd},
		"invalid": {"yesterday", validEnd},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := BuildAbeeDailyManualDebugRun(now, "test", conf, bounds[0], bounds[1]); err == nil {
				t.Fatal("unsafe window accepted")
			}
		})
	}
	conf.DailySummaryEnabled = true
	if _, _, err := BuildAbeeDailyManualDebugRun(now, "test", conf, "", ""); err == nil {
		t.Fatal("manual trigger accepted alongside formal daily scheduling")
	}
}

func TestManualAbeeDailyTriggerAllowlist(t *testing.T) {
	if !AbeeDailyManualTriggerUserAllowed("QC-User", []string{"qc-user"}) || AbeeDailyManualTriggerUserAllowed("other", []string{"qc-user"}) || AbeeDailyManualTriggerUserAllowed("qc-user", nil) {
		t.Fatal("manual trigger allowlist is not fail closed")
	}
}

func TestManualModeCannotAlsoFanOutToAllDebugChats(t *testing.T) {
	conf := manualTestConfig()
	conf.DailySummaryDebugAllAutoChatsEnabled = true
	if _, _, err := BuildAbeeDailyManualDebugRun(time.Now(), "test", conf, "", ""); err == nil {
		t.Fatal("manual and all-auto modes must not run together")
	}
}
